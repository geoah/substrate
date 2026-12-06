package substrate

import "time"

// NeighborhoodInput asks for the connected subgraph (seeds plus 1- or 2-hop
// neighbors) around explicit seed record paths or a bounded search query.
type NeighborhoodInput struct {
	// Seeds are record paths (`<kind>/<id>`) to start traversal from.
	// When empty, Q expands initial seed records via Search.
	Seeds []string `json:"seeds,omitempty"`
	// Q searches for initial seeds when Seeds is empty (or supplements Seeds
	// if both are provided).
	Q string `json:"q,omitempty"`
	// Mode selects the Search mode ("lexical", "semantic", or "hybrid") when Q
	// is set.
	Mode SearchMode `json:"mode,omitempty"`
	// SeedK bounds how many search hits become traversal seeds (default 5, max 25).
	SeedK int `json:"seedK,omitempty"`
	// Hops is the BFS traversal depth (1 or 2; default 1, capped at 2).
	Hops int `json:"hops,omitempty"`
	// Kinds optionally restricts returned neighbor (and searched seed) kinds;
	// explicit Seeds are always inspected even when outside Kinds unless the
	// caller lacks read access.
	Kinds []string `json:"kinds,omitempty"`
	// Relations optionally filters traversed edges by reference property name
	// (e.g. "source", "target", "about", "project", "assignees"). Empty means all.
	Relations []string `json:"relations,omitempty"`
	// Limit bounds the total number of nodes returned (default 50, max 200).
	Limit int `json:"limit,omitempty"`
	// IncludeInactive, when true, includes records whose status is
	// `superseded` or `rejected` or whose temporal validity window has expired
	// relative to AsOf. Defaults to false (active records only).
	IncludeInactive bool `json:"includeInactive,omitempty"`
	// AsOf sets the reference timestamp for temporal validity checks
	// (validFrom <= AsOf, validUntil > AsOf, validTo > AsOf). Defaults to now.
	AsOf *time.Time `json:"asOf,omitempty"`
}

// NeighborhoodNode is one hydrated record in a neighborhood subgraph, tagged
// with the shortest hop distance from any seed (0 for seeds).
type NeighborhoodNode struct {
	Hop    int     `json:"hop"`
	Record *Record `json:"record"`
}

// NeighborhoodEdge is one directed reference row observed during traversal:
// `(SrcKind/SrcID) --[Property]--> (DstKind/DstID)`.
type NeighborhoodEdge struct {
	SrcKind  string `json:"srcKind"`
	SrcID    string `json:"srcId"`
	Property string `json:"property"`
	DstKind  string `json:"dstKind"`
	DstID    string `json:"dstId"`
}

// NeighborhoodResult is the subgraph returned by Neighborhood. Nodes and Edges
// start non-nil so empty results serialize as `[]`.
type NeighborhoodResult struct {
	Nodes     []NeighborhoodNode `json:"nodes"`
	Edges     []NeighborhoodEdge `json:"edges"`
	Truncated bool               `json:"truncated,omitempty"`
}
