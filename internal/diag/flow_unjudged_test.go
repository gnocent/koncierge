package diag

import (
	"testing"

	"koncierge/internal/config"
	"koncierge/internal/model"
)

// A reading whose lag is not read is neither late nor up to date: it is counted apart.
func TestAReadingThatIsNotJudgedIsCounted(t *testing.T) {
	in := oneTopic(nil)
	in.Lags[0].Unreadable = "refused"
	fl := BuildFlow(in, model.NewFamilies(config.Families{}), FlowQuery{Level: LevelTopics})
	if fl.Reads.Total != 0 || fl.Reads.Unjudged != 1 {
		t.Errorf("reads: %+v", fl.Reads)
	}
}
