package employee

import (
	"context"
	"fmt"
	"log"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	"go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"
)

const (
	routeTTL               = 90 * 24 * time.Hour
	maxPointsPerShiftRoute = 2500
	minMoveMeters          = 12.0
	maxPlausibleSpeedKmh   = 150.0
	gatheringRadiusMeters  = 75.0
	gatheringMinDelegates  = 3
)

type RoutePoint struct {
	Lat      float64  `bson:"lat" json:"lat"`
	Lng      float64  `bson:"lng" json:"lng"`
	TS       int64    `bson:"ts" json:"ts"`
	Speed    *float64 `bson:"speed,omitempty" json:"speed,omitempty"`
	Accuracy *float64 `bson:"acc,omitempty" json:"acc,omitempty"`
	IsMock   bool     `bson:"is_mock,omitempty" json:"is_mock,omitempty"`
}

type BatchLocationRequest struct {
	SessionID string       `json:"session_id"`
	Points    []RoutePoint `json:"points"`
	ClientIP  string       `json:"-"`
}

type ShiftRouteDoc struct {
	RouteKey   string       `bson:"_id" json:"route_key"`
	EmployeeID string       `bson:"employee_id" json:"employee_id"`
	SessionID  string       `bson:"session_id" json:"session_id"`
	Points     []RoutePoint `bson:"points" json:"points"`
	DistanceKm float64      `bson:"distance_km" json:"distance_km"`
	UpdatedAt  time.Time    `bson:"updated_at" json:"updated_at"`
}

type ShiftRouteResponse struct {
	EmployeeID      string       `json:"employee_id"`
	SessionID       string       `json:"session_id"`
	DistanceKm      float64      `json:"gps_distance_km"`
	PointsCount     int          `json:"points_count"`
	EncodedPolyline string       `json:"route_polyline"`
	Points          []RoutePoint `json:"points"`
	StartedAt       *int64       `json:"started_at,omitempty"`
	LastPointAt     *int64       `json:"last_point_at,omitempty"`
}

type GatheringDelegateDTO struct {
	ID               string  `json:"id"`
	Name             string  `json:"name"`
	PersonalImage    string  `json:"personal_image"`
	Phone            string  `json:"phone"`
	MotorcycleNumber string  `json:"motorcycle_number"`
	Latitude         float64 `json:"latitude"`
	Longitude        float64 `json:"longitude"`
}

type GatheringZoneDTO struct {
	ID           string                 `json:"id"`
	CenterLat    float64                `json:"center_lat"`
	CenterLng    float64                `json:"center_lng"`
	RadiusMeters float64                `json:"radius_meters"`
	Count        int                    `json:"count"`
	Delegates    []GatheringDelegateDTO `json:"delegates"`
}

type ShiftRouteStore interface {
	AppendPoints(ctx context.Context, routeKey, empID, sessionID string, incoming []RoutePoint) (float64, int, error)
	GetRoute(ctx context.Context, routeKey string) (*ShiftRouteDoc, error)
	GetLatestForEmployee(ctx context.Context, empID string) (*ShiftRouteDoc, error)
}

func NewShiftRouteStoreFromEnv() ShiftRouteStore {
	uri := strings.TrimSpace(os.Getenv("MONGODB_URI"))
	if uri != "" {
		dbName := strings.TrimSpace(os.Getenv("MONGODB_DB"))
		if dbName == "" {
			dbName = "aams_live"
		}
		store, err := newMongoRouteStore(uri, dbName, "shift_routes")
		if err == nil {
			log.Printf("[ShiftRoute] Using MongoDB NoSQL store (db=%s, collection=shift_routes)", dbName)
			return store
		}
		log.Printf("[ShiftRoute] MongoDB unavailable (%v); falling back to in-memory NoSQL route store", err)
	}
	return newMemoryRouteStore()
}

// --- Geometry & Polyline Helpers ---

func haversineMeters(lat1, lng1, lat2, lng2 float64) float64 {
	const earthRadius = 6371000.0
	dLat := (lat2 - lat1) * math.Pi / 180.0
	dLng := (lng2 - lng1) * math.Pi / 180.0
	a := math.Sin(dLat/2)*math.Sin(dLat/2) +
		math.Cos(lat1*math.Pi/180.0)*math.Cos(lat2*math.Pi/180.0)*
			math.Sin(dLng/2)*math.Sin(dLng/2)
	return earthRadius * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}

func filterAndAccumulatePoints(existing []RoutePoint, incoming []RoutePoint) ([]RoutePoint, float64, int) {
	if len(incoming) == 0 {
		return nil, 0, 0
	}
	sort.Slice(incoming, func(i, j int) bool { return incoming[i].TS < incoming[j].TS })

	var last *RoutePoint
	if len(existing) > 0 {
		cp := existing[len(existing)-1]
		last = &cp
	}

	accepted := make([]RoutePoint, 0, len(incoming))
	var addedMeters float64

	for _, p := range incoming {
		if math.IsNaN(p.Lat) || math.IsNaN(p.Lng) || p.Lat < -90 || p.Lat > 90 || p.Lng < -180 || p.Lng > 180 {
			continue
		}
		if p.Lat == 0 && p.Lng == 0 {
			continue
		}
		if p.Accuracy != nil && *p.Accuracy > 45 {
			continue
		}
		if p.TS <= 0 {
			p.TS = time.Now().Unix()
		}
		if last != nil {
			dist := haversineMeters(last.Lat, last.Lng, p.Lat, p.Lng)
			if dist < minMoveMeters {
				continue
			}
			dt := float64(p.TS - last.TS)
			if dt > 0 {
				speedKmh := (dist / 1000.0) / (dt / 3600.0)
				if speedKmh > maxPlausibleSpeedKmh {
					continue
				}
			}
			addedMeters += dist
		}
		accepted = append(accepted, p)
		cp := p
		last = &cp
	}

	return accepted, addedMeters / 1000.0, len(accepted)
}

func EncodePolyline(points []RoutePoint) string {
	var b strings.Builder
	var prevLat, prevLng int64
	for _, p := range points {
		lat := int64(math.Round(p.Lat * 1e5))
		lng := int64(math.Round(p.Lng * 1e5))
		encodePolylineVal(&b, lat-prevLat)
		encodePolylineVal(&b, lng-prevLng)
		prevLat, prevLng = lat, lng
	}
	return b.String()
}

func encodePolylineVal(b *strings.Builder, v int64) {
	u := uint64(v << 1)
	if v < 0 {
		u = ^u
	}
	for u >= 0x20 {
		b.WriteByte(byte((0x20 | (u & 0x1f)) + 63))
		u >>= 5
	}
	b.WriteByte(byte(u + 63))
}

func DetectGatherings(locations []EmployeeLocationDTO) []GatheringZoneDTO {
	active := make([]EmployeeLocationDTO, 0, len(locations))
	for _, loc := range locations {
		if loc.IsShiftActive && loc.Latitude != nil && loc.Longitude != nil {
			active = append(active, loc)
		}
	}
	if len(active) < gatheringMinDelegates {
		return []GatheringZoneDTO{}
	}

	visited := make([]bool, len(active))
	zones := make([]GatheringZoneDTO, 0)

	for i := range active {
		if visited[i] {
			continue
		}
		cluster := []int{i}
		visited[i] = true
		for j := i + 1; j < len(active); j++ {
			if visited[j] {
				continue
			}
			d := haversineMeters(*active[i].Latitude, *active[i].Longitude, *active[j].Latitude, *active[j].Longitude)
			if d <= gatheringRadiusMeters {
				visited[j] = true
				cluster = append(cluster, j)
			}
		}
		if len(cluster) >= gatheringMinDelegates {
			var sumLat, sumLng float64
			delegates := make([]GatheringDelegateDTO, 0, len(cluster))
			for _, idx := range cluster {
				e := active[idx]
				sumLat += *e.Latitude
				sumLng += *e.Longitude
				delegates = append(delegates, GatheringDelegateDTO{
					ID:               e.ID,
					Name:             e.Name,
					PersonalImage:    e.PersonalImage,
					Phone:            e.Phone,
					MotorcycleNumber: e.MotorcycleNumber,
					Latitude:         *e.Latitude,
					Longitude:        *e.Longitude,
				})
			}
			cLat := sumLat / float64(len(cluster))
			cLng := sumLng / float64(len(cluster))
			zones = append(zones, GatheringZoneDTO{
				ID:           fmt.Sprintf("gather-%d-%.4f-%.4f", len(zones)+1, cLat, cLng),
				CenterLat:    cLat,
				CenterLng:    cLng,
				RadiusMeters: gatheringRadiusMeters,
				Count:        len(cluster),
				Delegates:    delegates,
			})
		}
	}
	return zones
}

// --- MongoDB Route Store ---

type mongoRouteStore struct {
	coll *mongo.Collection
}

func newMongoRouteStore(uri, dbName, collName string) (*mongoRouteStore, error) {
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
	ttlSeconds := int32(routeTTL.Seconds())
	_, _ = coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys:    bson.D{{Key: "updated_at", Value: 1}},
		Options: options.Index().SetExpireAfterSeconds(ttlSeconds),
	})
	_, _ = coll.Indexes().CreateOne(ctx, mongo.IndexModel{
		Keys: bson.D{{Key: "employee_id", Value: 1}, {Key: "updated_at", Value: -1}},
	})
	return &mongoRouteStore{coll: coll}, nil
}

func (s *mongoRouteStore) AppendPoints(ctx context.Context, routeKey, empID, sessionID string, incoming []RoutePoint) (float64, int, error) {
	existing, _ := s.GetRoute(ctx, routeKey)
	var prevPts []RoutePoint
	var baseDist float64
	if existing != nil {
		prevPts = existing.Points
		baseDist = existing.DistanceKm
	}
	accepted, addedKm, count := filterAndAccumulatePoints(prevPts, incoming)
	if count == 0 {
		return baseDist, 0, nil
	}

	now := time.Now().UTC()
	update := bson.D{
		{Key: "$setOnInsert", Value: bson.D{{Key: "employee_id", Value: empID}, {Key: "session_id", Value: sessionID}}},
		{Key: "$set", Value: bson.D{{Key: "updated_at", Value: now}}},
		{Key: "$inc", Value: bson.D{{Key: "distance_km", Value: addedKm}}},
		{Key: "$push", Value: bson.D{{Key: "points", Value: bson.D{
			{Key: "$each", Value: accepted},
			{Key: "$slice", Value: -maxPointsPerShiftRoute},
		}}}},
	}
	_, err := s.coll.UpdateOne(ctx, bson.D{{Key: "_id", Value: routeKey}}, update, options.UpdateOne().SetUpsert(true))
	return math.Round((baseDist+addedKm)*100) / 100, count, err
}

func (s *mongoRouteStore) GetRoute(ctx context.Context, routeKey string) (*ShiftRouteDoc, error) {
	var doc ShiftRouteDoc
	err := s.coll.FindOne(ctx, bson.D{{Key: "_id", Value: routeKey}}).Decode(&doc)
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

func (s *mongoRouteStore) GetLatestForEmployee(ctx context.Context, empID string) (*ShiftRouteDoc, error) {
	var doc ShiftRouteDoc
	err := s.coll.FindOne(
		ctx,
		bson.D{{Key: "employee_id", Value: empID}},
		options.FindOne().SetSort(bson.D{{Key: "updated_at", Value: -1}}),
	).Decode(&doc)
	if err != nil {
		return nil, err
	}
	return &doc, nil
}

// --- In-Memory NoSQL Route Store (Fallback) ---

type memoryRouteStore struct {
	mu   sync.RWMutex
	docs map[string]*ShiftRouteDoc
}

func newMemoryRouteStore() *memoryRouteStore {
	return &memoryRouteStore{docs: make(map[string]*ShiftRouteDoc)}
}

func (s *memoryRouteStore) AppendPoints(_ context.Context, routeKey, empID, sessionID string, incoming []RoutePoint) (float64, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	doc, ok := s.docs[routeKey]
	if !ok {
		doc = &ShiftRouteDoc{
			RouteKey:   routeKey,
			EmployeeID: empID,
			SessionID:  sessionID,
			Points:     make([]RoutePoint, 0, len(incoming)),
		}
		s.docs[routeKey] = doc
	}

	accepted, addedKm, count := filterAndAccumulatePoints(doc.Points, incoming)
	if count == 0 {
		return math.Round(doc.DistanceKm*100) / 100, 0, nil
	}

	doc.Points = append(doc.Points, accepted...)
	if len(doc.Points) > maxPointsPerShiftRoute {
		doc.Points = doc.Points[len(doc.Points)-maxPointsPerShiftRoute:]
	}
	doc.DistanceKm = math.Round((doc.DistanceKm+addedKm)*100) / 100
	doc.UpdatedAt = time.Now().UTC()
	return doc.DistanceKm, count, nil
}

func (s *memoryRouteStore) GetRoute(_ context.Context, routeKey string) (*ShiftRouteDoc, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	doc, ok := s.docs[routeKey]
	if !ok {
		return nil, nil
	}
	cp := *doc
	cp.Points = append([]RoutePoint(nil), doc.Points...)
	return &cp, nil
}

func (s *memoryRouteStore) GetLatestForEmployee(_ context.Context, empID string) (*ShiftRouteDoc, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var latest *ShiftRouteDoc
	for _, doc := range s.docs {
		if doc.EmployeeID != empID {
			continue
		}
		if latest == nil || doc.UpdatedAt.After(latest.UpdatedAt) {
			latest = doc
		}
	}
	if latest == nil {
		return nil, nil
	}
	cp := *latest
	cp.Points = append([]RoutePoint(nil), latest.Points...)
	return &cp, nil
}
