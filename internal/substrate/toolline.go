package substrate

// ToolLine is how one tool call reads to a person: an icon and one sentence
// in three forms. The engine writes it when the call is made, from what the
// tool declares and the call's arguments (decision record 0381). A client
// shows Doing while the call runs, Done when it ended well, and Action when
// it failed, was canceled or waits for approval.
type ToolLine struct {
	// Icon is one word of a closed list that may grow: a client draws a word
	// it does not know as "tool".
	Icon   string `json:"icon"`
	Action string `json:"action"`
	Doing  string `json:"doing"`
	Done   string `json:"done"`
}
