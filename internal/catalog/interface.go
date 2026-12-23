package catalog

import (
	"context"
	"time"

	"github.com/sk3y04/provenance-engine/internal/archive"
)

// Backend is the full persistence interface for archived revisions,
// collections, entities, and search.
type Backend interface {
	Init(ctx context.Context) error
	Close() error

	CollectionStore
	RevisionStore
	EntityStore
	SearchStore
}

// CollectionStore persists archive collection metadata.
type CollectionStore interface {
	UpsertCollection(ctx context.Context, col archive.Collection) error
	GetCollection(ctx context.Context, name string) (*archive.Collection, error)
	ListCollections(ctx context.Context) ([]archive.Collection, error)
}

// RevisionStore persists archived revisions and their relations.
type RevisionStore interface {
	InsertRevision(ctx context.Context, rev *archive.Revision, collectionName string) error
	GetRevision(ctx context.Context, id string) (*archive.Revision, error)
	ListRevisions(ctx context.Context, collectionName string) ([]archive.Revision, error)
	ListRevisionIDsByCollection(ctx context.Context, collectionName string) ([]string, error)
	DeleteRevisionsByCollection(ctx context.Context, collectionName string) error
}

// EntityStore retrieves individual entities by revision and external ID.
type EntityStore interface {
	GetEntity(ctx context.Context, revisionID, externalID string) (*archive.Entity, error)
}

// SearchOptions narrows and paginates a catalog search.
type SearchOptions struct {
	CollectionName string
	Kind           string
	Limit          int
	Offset         int
}

// SearchHit is one matching entity returned by a catalog search.
type SearchHit struct {
	Title          string    `json:"title"`
	Headline       string    `json:"headline"`
	URL            string    `json:"url"`
	CollectionName string    `json:"collection_name"`
	RevisionID     string    `json:"revision_id"`
	EntityID       string    `json:"entity_id"`
	CapturedAt     time.Time `json:"captured_at"`
	Author         string    `json:"author,omitempty"`
	Kind           string    `json:"kind,omitempty"`
	Rank           float64   `json:"rank"`
}

// SearchResult holds the total match count and the current page of hits.
type SearchResult struct {
	Total int         `json:"total"`
	Hits  []SearchHit `json:"hits"`
}

// SearchStore queries archived entities.
type SearchStore interface {
	Search(ctx context.Context, query string, opts SearchOptions) (*SearchResult, error)
}

var defaultStore Backend

// SetStore sets the process-wide catalog store.
func SetStore(s Backend) {
	defaultStore = s
}

// Store returns the process-wide catalog store, or nil when unset.
func Store() Backend {
	return defaultStore
}

// HasStore reports whether a process-wide catalog store is set.
func HasStore() bool {
	return defaultStore != nil
}
