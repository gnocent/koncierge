package clusters

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"koncierge/internal/api"
	"koncierge/internal/kafkaclient"
	"koncierge/internal/store"
)

// A plan of message.produce runs once. The preview gives an execution token, random, bound by a signature to the
// fingerprint of the plan, to the person and to the cluster, and good for execTokenLife. The execution consumes it
// BEFORE it writes, in the write that records the entry of intent in the journal (store.AuditBeginOnce): a second
// call with the same token never writes, it gives back what the first recorded, or says that the result is not
// known and which entry of the journal to read. A write that ends badly (the connection cut, no answer) so cannot be
// run again by asking again: whoever wants the gesture twice has to preview it again, which is a decision.

// execTokenLife is how long a preview may wait for its confirmation.
const execTokenLife = 30 * time.Minute

// Names of the server secrets of this file and of the fingerprint of a plan that holds content.
const (
	secretExecToken  = "exec-token"
	secretProduceFPR = "produce-fingerprint"
)

// tokenID is what the database keeps of a token: its hash.
func tokenID(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// tokenMAC signs what a token is bound to.
func tokenMAC(key []byte, cluster, actor, fingerprint, nonce, expires string) string {
	m := hmac.New(sha256.New, key)
	for _, part := range []string{"exec-token", cluster, actor, fingerprint, nonce, expires} {
		m.Write([]byte(part))
		m.Write([]byte{0})
	}
	return hex.EncodeToString(m.Sum(nil))
}

// issueToken makes the execution token of a plan for a person on a cluster.
func (h *handlers) issueToken(ctx context.Context, cluster, actor, fingerprint string) (string, error) {
	key, err := h.s.Store().Secret(ctx, secretExecToken)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, 16)
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	n, exp := hex.EncodeToString(nonce), strconv.FormatInt(h.s.Now().Add(execTokenLife).UnixMilli(), 10)
	return n + "." + exp + "." + tokenMAC(key, cluster, actor, fingerprint, n, exp), nil
}

// execToken is a token that has been read: its signature holds for this person, this cluster and this fingerprint.
type execToken struct {
	id      string
	expires time.Time
}

// openToken checks the signature of a token for a person, a cluster and a fingerprint. It says nothing of its life
// or of its use: a token that has been consumed answers a second call even after its date.
func (h *handlers) openToken(ctx context.Context, token, cluster, actor, fingerprint string) (*execToken, error) {
	key, err := h.s.Store().Secret(ctx, secretExecToken)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, errTokenInvalid
	}
	exp, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || !hmac.Equal([]byte(parts[2]), []byte(tokenMAC(key, cluster, actor, fingerprint, parts[0], parts[1]))) {
		return nil, errTokenInvalid
	}
	return &execToken{id: tokenID(token), expires: time.UnixMilli(exp)}, nil
}

var (
	errTokenRequired = api.Error(http.StatusBadRequest, "execution_token_required", "a message.produce runs once: preview it, and send the execution_token of the preview with the fingerprint")
	errTokenInvalid  = api.Error(http.StatusBadRequest, "execution_token_invalid", "the execution token is not the one of this preview for this person on this cluster: preview the gesture again")
	errTokenExpired  = api.Error(http.StatusConflict, "execution_token_expired", "the preview waited too long to be confirmed: review it again")
)

// What every answer of a call whose token was consumed says (the result, a refusal that Kafka certainly made, or no
// knowledge of the result): plan_finished, that this plan is over and the only way to write again is a new preview, which
// is a new decision; and replayed, whether the answer is the one that the first call recorded (true) or the one that this
// call got by running (false). A screen that takes "Confirm" away and says which of the two it reads depends on them.

// consumedAnswer is the body of the error that ends a call whose token was consumed. AuditID is the entry of the journal
// that says what Koncierge saw.
type consumedAnswer struct {
	Error        string `json:"error"`
	Code         string `json:"code"`
	AuditID      int64  `json:"audit_id"`
	PlanFinished bool   `json:"plan_finished"`
	Replayed     bool   `json:"replayed"`
}

func consumedError(w http.ResponseWriter, status int, code, msg string, entry int64, replayed bool) {
	api.WriteJSON(w, status, consumedAnswer{msg, code, entry, true, replayed})
}

// unknownResult is the answer to a gesture whose outcome nobody knows: it may have been written, wholly or in part,
// and the entry of the journal tells what Koncierge saw. It is the same for the call that lost the answer (502) and
// for the calls after it (409): the code is stable and audit_id is the entry to read.
func unknownResult(w http.ResponseWriter, status int, entry int64, replayed bool) {
	consumedError(w, status, "produce_result_unknown", "the result of this gesture is not known: Kafka may have written some or all of its messages. Read the topic before writing again; the entry "+
		strconv.FormatInt(entry, 10)+" of the journal says what Koncierge saw", entry, replayed)
}

// replayExecution answers a call whose token was consumed already: what the first recorded, never a new writing.
func replayExecution(w http.ResponseWriter, rec store.ExecToken) {
	switch rec.State {
	case store.ExecDone:
		// The recorded answer, said to be the first call's.
		var answer map[string]json.RawMessage
		if err := json.Unmarshal([]byte(rec.Result), &answer); err != nil {
			unknownResult(w, http.StatusConflict, rec.AuditID, true)
			return
		}
		answer["replayed"] = json.RawMessage("true")
		api.WriteJSON(w, http.StatusOK, answer)
	case store.ExecFailed:
		// Nothing was written: the answer that the first call got.
		consumedError(w, http.StatusBadGateway, "action_failed", rec.Result, rec.AuditID, true)
	default:
		unknownResult(w, http.StatusConflict, rec.AuditID, true)
	}
}

// uncertainWrite marks the error of a message.produce that Kafka may have applied all the same.
type uncertainWrite struct{ err error }

func (e *uncertainWrite) Error() string { return e.err.Error() }
func (e *uncertainWrite) Unwrap() error { return e.err }

// uncertain marks the error of a write that did not say it was not applied.
func uncertain(err error) error {
	if err != nil && !errors.Is(err, kafkaclient.ErrNotSent) && kafkaclient.Unsure(err) {
		return &uncertainWrite{err}
	}
	return err
}

// finishToken records how a run ended, for the calls that come after it. It is written whatever the client does.
func (h *handlers) finishToken(ctx context.Context, tok *execToken, state, result string) {
	if err := h.s.Store().FinishExecToken(context.WithoutCancel(ctx), tok.id, state, result); err != nil {
		h.reg.log.Error("execution token: the outcome was not written", "err", err)
	}
}

// executionAnswer is the body of the answer to an execution that ran: the result, and the warning of a gesture that
// Kafka took in part.
type executionAnswer struct {
	Result any `json:"result,omitempty"`
	// Warning is, for a gesture of messages that Kafka took in part, what says so: the result holds
	// the messages written and the others.
	Warning *note `json:"warning,omitempty"`
	// PlanFinished and Replayed are set on the answer of a message.produce whose token was consumed (see consumedAnswer).
	PlanFinished bool  `json:"plan_finished,omitempty"`
	Replayed     *bool `json:"replayed,omitempty"`
	// AuditID is, with PlanFinished, the entry of the journal that says this gesture.
	AuditID int64 `json:"audit_id,omitempty"`
}

// produceKey is the secret that the fingerprint of a message.produce is signed with: the plan covers the content of the
// messages, and a plain hash of it would let whoever reads a fingerprint test a guess of a masked field. It is made for
// one person on one cluster: the same content planned by another person, or on another cluster, has another fingerprint,
// so that a fingerprint that one person was given tells nothing to another who plans a guess.
func (h *handlers) produceKey(ctx context.Context, cluster, person string) ([]byte, error) {
	secret, err := h.s.Store().Secret(ctx, secretProduceFPR)
	if err != nil {
		return nil, err
	}
	return derived(secret, "fingerprint", cluster, person), nil
}

// approvalTicket is what an approver reads in place of the fingerprint of a request to produce: the fingerprint that
// the server computes for the request (the author's, see recompute) signed again for this request and this approver. The
// approver sends it back to approve, and the server compares it with the one it computes now; it moves when the plan
// does, and it is of no use to compare with the fingerprint of a guess (it is bound to the request and to the person, and
// no route gives one for a plan that nobody requested).
func (h *handlers) approvalTicket(ctx context.Context, cluster string, approval int64, approver, fingerprint string) (string, error) {
	secret, err := h.s.Store().Secret(ctx, secretProduceFPR)
	if err != nil {
		return "", err
	}
	m := hmac.New(sha256.New, derived(secret, "approval-ticket", cluster, approver, strconv.FormatInt(approval, 10)))
	m.Write([]byte(fingerprint))
	return hex.EncodeToString(m.Sum(nil)), nil
}

// derived makes a key from a secret for a use, each part of the use being set apart from the others.
func derived(secret []byte, parts ...string) []byte {
	m := hmac.New(sha256.New, secret)
	for _, p := range parts {
		m.Write([]byte(p))
		m.Write([]byte{0})
	}
	return m.Sum(nil)
}
