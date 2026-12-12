package masking

// KeyFingerprint gives the fingerprint that the method hash writes in place of the key, and true, when the rule of the key is hash
// and the masker has its key: the same key gives the same fingerprint, so a count of keys can go on without the keys. With any other
// rule (or hash without a key, which hides as all does) it says false: nothing of the key may be told.
func (p *Plan) KeyFingerprint(raw []byte) (string, bool) {
	if p == nil || p.key == nil || p.key.rule == nil {
		return "", false
	}
	r := p.key.rule
	if r.kind != kHash || len(r.hashKey) == 0 || len(p.key.kids) > 0 || p.key.star != nil {
		return "", false
	}
	return r.hashBytes(raw), true
}
