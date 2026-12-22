package engine

// A run's write limit is what its caller may write, and holds it beside its
// own declaration (effectiveEmit). A run goes on later with no caller: an
// answer, a decision, a finished job or a watched pull request resumes its
// thread. A sub-agent's limit is read again up its parents (inheritReview). A
// scheduled follow-up and an agent a function tool runs have no parent thread
// to read it from, so their own thread keeps it.

const (
	propThreadWriteLimit      = "writeLimit"
	propThreadWriteLimitKinds = "kinds"
)

// storeWriteLimit adds to a new thread's properties the limit that no parent
// thread would answer for. An empty limit is stored: that run writes nothing.
func (in agentInvocation) storeWriteLimit(props map[string]any) {
	if in.ceilinged && in.parent == "" {
		props[propThreadWriteLimit] = map[string]any{propThreadWriteLimitKinds: stringsToAny(in.emitCeiling)}
	}
}

// holdToThread narrows what the run may write to the limit thread keeps. One
// that keeps none, a chat's or one from before limits were kept, narrows
// nothing.
func (l *agentLoop) holdToThread(thread *erow) {
	if limit, ok := thread.Props[propThreadWriteLimit].(map[string]any); ok {
		l.emit = effectiveEmit(l.emit, anyStrings(limit[propThreadWriteLimitKinds]), true)
	}
}
