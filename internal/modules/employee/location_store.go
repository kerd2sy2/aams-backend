package employee

import (
	"context"
	"log"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const liveLocationTTL = 6 * time.Hour

// LiveLocationDoc is stored exclusively in NoSQL (MongoDB when MONGODB_URI is set,
// or an in-memory TTL document store otherwise) — never persisted to PostgreSQL.
type LiveLocationDoc struct {
	EmployeeID     string    `bson:"_id" json:"employee_id"`
	Latitude       float64   `bson:"latitude" json:"latitude"`
	Longitude      float64   `bson:"longitude" json:"longitude"`
	Speed          *float64  `bson:"speed,omitempty" json:"speed,omitempty"`
	Heading        *float64  `bson:"heading,omitempty" json:"heading,omitempty"`
	IsVPN          bool      `bson:"is_vpn" json:"is_vpn"`
	IsMockLocation bool      `bson:"is_mock_location" json:"is_mock_location"`
	OutOfZone      bool      `bson:"out_of_zone" json:"out_of_zone"`
	UpdatedAt      time.Time `bson:"updated_at" json:"updated_at"`
}

type LiveLocationStore interface {
	Upsert(ctx context.Context, doc LiveLocationDoc) error
	ListActive(ctx context.Context) ([]LiveLocationDoc, error)
}

// NewLiveLocationStoreFromEnv returns a MongoDB-backed NoSQL store when MONGODB_URI is configured,
// and falls back cleanly to a thread-safe in-memory NoSQL KV store with TTL (zero SQL writes in both modes).
func NewLiveLocationStoreFromEnv() LiveLocationStore {
	uri := strings.TrimSpace(os.Getenv("MONGODB_URI"))
	if uri != "" {
		dbName := strings.TrimSpace(os.Getenv("MONGODB_DB"))
		if dbName == "" {
			dbName = "aams_live"
		}
		store, err := newMongoLocationStore(uri, dbName, "delegate_locations")
		if err == nil {
			log.Printf("[LiveLocation] Using MongoDB NoSQL store (db=%s, collection=delegate_locations)", dbName)
			return store
		}
		log.Printf("[LiveLocation] MongoDB unavailable (%v); falling back to in-memory NoSQL store", err)
	}
	return newMemoryLocationStore()
}

// --- MongoDB NoSQL Store ---

type mongoLocationStore struct {
	coll *mongo.Collection
}

func newMongoLocationStore(uri, dbName, collName string) (*mongoLocationStore, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	client, err := mongo.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		return nil, err
	}
	if err := client.Ping(ctx, nil); err != nil {
		_ = client.Disconnect(context.Background())
		return nil, err
	}

	coll := client.Database(dbName).Collection(collName)
	ttlSeconds := int32(liveLocationTTL.Seconds())
	_, _ = coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "updated_at", Value: 1}},
		Options: options.Index().SetExpireAfterSeconds(ttlSeconds),
	})

	return &mongoLocationStore{coll: coll}, nil
}

func (s *mongoLocationStore) Upsert(ctx context.Context, doc LiveLocationDoc) error {
	if doc.UpdatedAt.IsZero() {
		doc.UpdatedAt = time.Now().UTC()
	}
	_, err := s.coll.ReplaceOne(
		ctx,
		bson.D{{Key: "_id", Value: doc.EmployeeID}},
		doc,
		options.Replace().SetUpsert(true),
	)
	return err
}

func (s *mongoLocationStore) ListActive(ctx context.Context) ([]LiveLocationDoc, error) {
	cutoff := time.Now().UTC().Add(-liveLocationTTL)
	cur, err := s.coll.Find(ctx, bson.D{{Key: "updated_at", Value: bson.D{{Key: "$gte", Value: cutoff}}}})
	if err != nil {
		return nil, err
	}
	defer cur.Close(ctx)

	docs := make([]LiveLocationDoc, 0)
	if err := cur.All(ctx, &docs); err != nil {
		return nil, err
	}
	return docs, nil
}

// --- In-Memory NoSQL KV Store (Zero SQL writes, automatic TTL expiry) ---

type memoryLocationStore struct {
	mu   sync.RWMutex
	docs map[uuid.UUID]LiveLocationDoc
}

func newMemoryLocationStore() *memoryLocationStore {
	return &memoryLocationStore{
		docs: make(map[uuid.UUID]LiveLocationDoc),
	}
}

func (s *memoryLocationStore) Upsert(_ context.Context, doc LiveLocationDoc) error {
	id, err := uuid.Parse(doc.EmployeeID)
	if err != nil {
		return err
	}
	if doc.UpdatedAt.IsZero() {
		doc.UpdatedAt = time.Now().UTC()
	}
	s.mu.Lock()
	s.docs[id] = doc
	s.mu.Unlock()
	return nil
}

func (s *memoryLocationStore) ListActive(_ context.Context) ([]LiveLocationDoc, error) {
	cutoff := time.Now().UTC().Add(-liveLocationTTL)
	s.mu.RLock()
	out := make([]LiveLocationDoc, 0, len(s.docs))
	expired := make([]uuid.UUID, 0)
	for id, doc := range s.docs {
		if doc.UpdatedAt.Before(cutoff) {
			expired = append(expired, id)
			continue
		}
		out = append(out, doc)
	}
	s.mu.RUnlock()

	if len(expired) > 0 {
		s.mu.Lock()
		for _, id := range expired {
			if doc, ok := s.docs[id]; ok && doc.UpdatedAt.Before(cutoff) {
				delete(s.docs, id)
			}
		}
		s.mu.Unlock()
	}
	return out, nil
}
