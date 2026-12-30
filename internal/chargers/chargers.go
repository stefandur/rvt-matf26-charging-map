package chargers

import (
	"cmp"
	"math"
	"slices"
	"strconv"
	"strings"

	"ev-chargers/internal/towns"
)

type Item struct {
	ChargerID string `dynamodbav:"chargerId" json:"chargerId"`
	Town               string   `dynamodbav:"town,omitempty" json:"town,omitempty"`
	TownName           string   `dynamodbav:"townName,omitempty" json:"townName,omitempty"`
	TownRaw            string   `dynamodbav:"townRaw,omitempty" json:"townRaw,omitempty"`
	Title              string   `dynamodbav:"title,omitempty" json:"title,omitempty"`
	AddressLine1       string   `dynamodbav:"addressLine1,omitempty" json:"addressLine1,omitempty"`
	Postcode           string   `dynamodbav:"postcode,omitempty" json:"postcode,omitempty"`
	Latitude           *float64 `dynamodbav:"latitude,omitempty" json:"latitude,omitempty"`
	Longitude          *float64 `dynamodbav:"longitude,omitempty" json:"longitude,omitempty"`
	NumberOfPoints     int      `dynamodbav:"numberOfPoints,omitempty" json:"numberOfPoints,omitempty"`
	IsRecentlyVerified *bool    `dynamodbav:"isRecentlyVerified,omitempty" json:"isRecentlyVerified,omitempty"`
	MaxPowerKW     *float64 `dynamodbav:"maxPowerKW,omitempty" json:"maxPowerKW,omitempty"`
	ConnectorTypes []string `dynamodbav:"connectorTypes,omitempty,stringset" json:"connectorTypes,omitempty"`
	Details *Details `dynamodbav:"details,omitempty" json:"details,omitempty"`
}

var ListFields = []string{
	"chargerId", "town", "townName", "townRaw", "title", "addressLine1", "postcode",
	"latitude", "longitude", "numberOfPoints", "isRecentlyVerified", "maxPowerKW", "connectorTypes",
}

var ConnectorKinds = []string{"CCS", "Type 2", "CHAdeMO", "Tesla"}

type Details struct {
	AddressLine2         string       `dynamodbav:"addressLine2,omitempty" json:"addressLine2,omitempty"`
	AccessComments       string       `dynamodbav:"accessComments,omitempty" json:"accessComments,omitempty"`
	Operator             string       `dynamodbav:"operator,omitempty" json:"operator,omitempty"`
	OperatorWebsite      string       `dynamodbav:"operatorWebsite,omitempty" json:"operatorWebsite,omitempty"`
	UsageType            string       `dynamodbav:"usageType,omitempty" json:"usageType,omitempty"`
	UsageCost            string       `dynamodbav:"usageCost,omitempty" json:"usageCost,omitempty"`
	Status               string       `dynamodbav:"status,omitempty" json:"status,omitempty"`
	IsOperational        *bool        `dynamodbav:"isOperational,omitempty" json:"isOperational,omitempty"`
	GeneralComments      string       `dynamodbav:"generalComments,omitempty" json:"generalComments,omitempty"`
	DateLastVerified     string       `dynamodbav:"dateLastVerified,omitempty" json:"dateLastVerified,omitempty"`
	DateLastStatusUpdate string       `dynamodbav:"dateLastStatusUpdate,omitempty" json:"dateLastStatusUpdate,omitempty"`
	DateCreated          string       `dynamodbav:"dateCreated,omitempty" json:"dateCreated,omitempty"`
	Connections          []Connection `dynamodbav:"connections" json:"connections"`
}

// Connection is one connector type of a charger.
type Connection struct {
	Type        string   `dynamodbav:"type" json:"type"`
	PowerKW     *float64 `dynamodbav:"powerKW,omitempty" json:"powerKW,omitempty"`
	CurrentType string   `dynamodbav:"currentType,omitempty" json:"currentType,omitempty"`
	Quantity    *int     `dynamodbav:"quantity,omitempty" json:"quantity,omitempty"`
	Status      string   `dynamodbav:"status,omitempty" json:"status,omitempty"`
	Amps        *float64 `dynamodbav:"amps,omitempty" json:"amps,omitempty"`
	Voltage     *float64 `dynamodbav:"voltage,omitempty" json:"voltage,omitempty"`
	Comments    string   `dynamodbav:"comments,omitempty" json:"comments,omitempty"`
}

// SummaryKey is the key of the one summary item in the meta table.
const SummaryKey = "summary"

// Summary is written by every sync: when it ran, how many chargers, and how many chargers each town has.
// DynamoDB has no GROUP BY, so we count while writing, and GET /towns is one GetItem.
type Summary struct {
	MetaKey      string      `dynamodbav:"metaKey" json:"-"`
	SyncedAt     string      `dynamodbav:"syncedAt" json:"syncedAt"`
	ChargerCount int         `dynamodbav:"chargerCount" json:"chargerCount"`
	Towns        []TownCount `dynamodbav:"towns" json:"towns"`
}

// TownCount is one town in the town list: {"town": "cacak", "name": "Čačak", "count": 11}.
type TownCount struct {
	Town  string `dynamodbav:"town" json:"town"`
	Name  string `dynamodbav:"name" json:"name"`
	Count int    `dynamodbav:"count" json:"count"`
}

// OCMCharger is one charger as Open Charge Map returns it (see docs/ocm-primer.json). Only the fields we
// use. A missing object or value stays nil or "".
type OCMCharger struct {
	ID                   int
	AddressInfo          OCMAddress
	NumberOfPoints       int
	IsRecentlyVerified   *bool
	StatusType           *OCMRef
	OperatorInfo         *OCMOperator
	UsageType            *OCMRef
	UsageCost            string
	GeneralComments      string
	DateLastVerified     string
	DateLastStatusUpdate string
	DateCreated          string
	Connections          []OCMConnection
}

type OCMAddress struct {
	Title, AddressLine1, AddressLine2, Town, Postcode, AccessComments string
	Latitude, Longitude                                               *float64
}

// OCMRef is one of OCM's reference objects: {"ID": 33, "Title": "CCS (Type 2)"}.
type OCMRef struct {
	Title         string
	IsOperational *bool
}

type OCMOperator struct {
	Title, WebsiteURL string
}

type OCMConnection struct {
	ConnectionTypeID *int
	ConnectionType   *OCMRef
	PowerKW          *float64
	CurrentType      *OCMRef
	Quantity         *int
	StatusType       *OCMRef
	Amps, Voltage    *float64
	Comments         string
}

// titleOf: OCM's reference object -> its title, or "" when there is none.
func titleOf(ref *OCMRef) string {
	if ref == nil {
		return ""
	}
	return ref.Title
}

func toConnection(c OCMConnection) Connection {
	kind := titleOf(c.ConnectionType)
	if kind == "" {
		id := "?"
		if c.ConnectionTypeID != nil {
			id = strconv.Itoa(*c.ConnectionTypeID)
		}
		kind = "Tip #" + id
	}
	return Connection{
		Type:        kind,
		PowerKW:     c.PowerKW,
		CurrentType: titleOf(c.CurrentType),
		Quantity:    c.Quantity,
		Status:      titleOf(c.StatusType),
		Amps:        c.Amps,
		Voltage:     c.Voltage,
		Comments:    c.Comments,
	}
}

// connectorKind is the kind of a connector from OCM's name for it: "CCS (Type 2)" -> "CCS",
// "Type 2 (Socket Only)" -> "Type 2". "" for the rest (CEE 5 Pin, Unknown…), which are not filtered on.
func connectorKind(name string) string {
	name = strings.ToLower(name)
	switch {
	case strings.Contains(name, "ccs"): // before Type 2, because of "CCS (Type 2)"
		return "CCS"
	case strings.Contains(name, "chademo"):
		return "CHAdeMO"
	case strings.Contains(name, "tesla"), strings.Contains(name, "nacs"):
		return "Tesla"
	case strings.HasPrefix(name, "type 2"), strings.Contains(name, "mennekes"):
		return "Type 2"
	}
	return ""
}

// powerAndKinds is the highest power of the connectors (nil when none says), and their kinds, in the
// order of ConnectorKinds.
func powerAndKinds(connections []Connection) (*float64, []string) {
	var maxPower *float64
	var kinds []string
	for _, c := range connections {
		if c.PowerKW != nil && *c.PowerKW > 0 && (maxPower == nil || *c.PowerKW > *maxPower) {
			power := *c.PowerKW
			maxPower = &power
		}
		if kind := connectorKind(c.Type); kind != "" && !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	slices.SortFunc(kinds, func(a, b string) int {
		return cmp.Compare(slices.Index(ConnectorKinds, a), slices.Index(ConnectorKinds, b))
	})
	return maxPower, kinds
}

// numberOfPoints is OCM's NumberOfPoints. Often missing: then the number of connectors in Connections.
// 0 means unknown, and is left out.
func numberOfPoints(c OCMCharger) int {
	if c.NumberOfPoints > 0 {
		return c.NumberOfPoints
	}
	points := 0
	for _, connection := range c.Connections {
		if connection.Quantity != nil && *connection.Quantity > 0 {
			points += *connection.Quantity
		} else {
			points++
		}
	}
	return points
}

// ToItem turns one OCM charger into one item for our DynamoDB table.
func ToItem(c OCMCharger) Item {
	address := c.AddressInfo
	town := towns.FromAddress(address.Town, address.Latitude, address.Longitude)
	townName := ""
	if town != "" {
		townName = towns.Name(town)
	}
	status := c.StatusType
	if status == nil {
		status = &OCMRef{}
	}
	operator := c.OperatorInfo
	if operator == nil {
		operator = &OCMOperator{}
	}
	connections := make([]Connection, 0, len(c.Connections))
	for _, connection := range c.Connections {
		connections = append(connections, toConnection(connection))
	}
	maxPower, kinds := powerAndKinds(connections)
	return Item{
		ChargerID:          strconv.Itoa(c.ID),
		Town:               town,
		TownName:           townName,
		TownRaw:            address.Town,
		Title:              address.Title,
		AddressLine1:       address.AddressLine1,
		Postcode:           address.Postcode,
		Latitude:           address.Latitude,
		Longitude:          address.Longitude,
		NumberOfPoints:     numberOfPoints(c),
		IsRecentlyVerified: c.IsRecentlyVerified,
		MaxPowerKW:         maxPower,
		ConnectorTypes:     kinds,
		Details: &Details{
			AddressLine2:         address.AddressLine2,
			AccessComments:       address.AccessComments,
			Operator:             operator.Title,
			OperatorWebsite:      operator.WebsiteURL,
			UsageType:            titleOf(c.UsageType),
			UsageCost:            c.UsageCost,
			Status:               status.Title,
			IsOperational:        status.IsOperational,
			GeneralComments:      c.GeneralComments,
			DateLastVerified:     c.DateLastVerified,
			DateLastStatusUpdate: c.DateLastStatusUpdate,
			DateCreated:          c.DateCreated,
			Connections:          connections,
		},
	}
}

// Summarize builds the summary item: when, how many, and the towns with their number of chargers.
func Summarize(items []Item, syncedAt string) Summary {
	byTown := map[string]*TownCount{}
	for _, item := range items {
		if item.Town == "" {
			continue
		}
		if byTown[item.Town] == nil {
			byTown[item.Town] = &TownCount{Town: item.Town, Name: item.TownName}
		}
		byTown[item.Town].Count++
	}
	list := make([]TownCount, 0, len(byTown))
	for _, town := range byTown {
		list = append(list, *town)
	}
	// By the normalized name, so "Čačak" comes with the C's and not after Z.
	slices.SortFunc(list, func(a, b TownCount) int { return cmp.Compare(a.Town, b.Town) })
	return Summary{MetaKey: SummaryKey, SyncedAt: syncedAt, ChargerCount: len(items), Towns: list}
}

// NearbyCharger is a charger with its distance from the point the user chose ("Punjači u blizini").
type NearbyCharger struct {
	Item
	DistanceKm float64 `json:"distanceKm"`
}

// Nearby returns the chargers at most radiusKm from the point, nearest first, and the nearest charger of
// all (also when it is outside the circle, so the page can say how far the nearest one is). Chargers
// without coordinates are skipped. nearest is nil only when no charger has coordinates.
func Nearby(items []Item, lat, lon, radiusKm float64) (inCircle []NearbyCharger, nearest *NearbyCharger) {
	all := make([]NearbyCharger, 0, len(items))
	for _, item := range items {
		if item.Latitude == nil || item.Longitude == nil {
			continue
		}
		km := towns.DistanceKm(lat, lon, *item.Latitude, *item.Longitude)
		// Meters are enough: 1.234 km.
		all = append(all, NearbyCharger{Item: item, DistanceKm: math.Round(km*1000) / 1000})
	}
	slices.SortStableFunc(all, func(a, b NearbyCharger) int { return cmp.Compare(a.DistanceKm, b.DistanceKm) })
	if len(all) == 0 {
		return []NearbyCharger{}, nil
	}
	end := 0
	for end < len(all) && all[end].DistanceKm <= radiusKm {
		end++
	}
	return all[:end], &all[0]
}
