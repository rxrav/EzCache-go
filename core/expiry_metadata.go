package core

// ExpiryMetadata stores when a key was set and how long it is valid for (in ms).
type ExpiryMetadata struct {
	SetAt    int64 `json:"setAt"`
	ValidFor int64 `json:"validFor"`
}
