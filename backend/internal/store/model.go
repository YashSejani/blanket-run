package store

// Bundle statuses. A bundle moves AVAILABLE -> CLAIMED -> DELIVERED, and can be
// released from CLAIMED back to AVAILABLE by the volunteer holding it.
const (
	StatusAvailable = "AVAILABLE"
	StatusClaimed   = "CLAIMED"
	StatusDelivered = "DELIVERED"
)

// Items counts what a bundle holds or what a shelter still needs.
type Items struct {
	Blankets int `json:"blankets" dynamodbav:"blankets"`
	Jackets  int `json:"jackets" dynamodbav:"jackets"`
}

// Minus returns the needs left after a delivery, never going below zero.
func (n Items) Minus(d Items) Items {
	return Items{
		Blankets: max(0, n.Blankets-d.Blankets),
		Jackets:  max(0, n.Jackets-d.Jackets),
	}
}

// Valid reports whether no count is negative.
func (n Items) Valid() bool { return n.Blankets >= 0 && n.Jackets >= 0 }

// Point is a collection point where donations are dropped off.
type Point struct {
	ID   string `json:"id" dynamodbav:"id"`
	Name string `json:"name" dynamodbav:"name"`
	Area string `json:"area" dynamodbav:"area"`
}

// Shelter is a night shelter that asks for items. NeedsVersion increases on
// every change to Needs and is the optimistic lock for "needs changed mid-route".
type Shelter struct {
	ID           string `json:"id" dynamodbav:"id"`
	Name         string `json:"name" dynamodbav:"name"`
	Area         string `json:"area" dynamodbav:"area"`
	Needs        Items  `json:"needs" dynamodbav:"needs"`
	NeedsVersion int    `json:"needsVersion" dynamodbav:"needsVersion"`
	UpdatedAt    string `json:"updatedAt" dynamodbav:"updatedAt"`
}

// Bundle is the unit of stock: it is never split, so a point's stock is simply
// its AVAILABLE bundles. Version increases on every write to the bundle.
type Bundle struct {
	ID               string `json:"id" dynamodbav:"id"`
	PointID          string `json:"pointId" dynamodbav:"pointId"`
	Items            Items  `json:"items" dynamodbav:"items"`
	Status           string `json:"status" dynamodbav:"status"`
	ClaimedBy        string `json:"claimedBy,omitempty" dynamodbav:"claimedBy,omitempty"`
	ShelterID        string `json:"shelterId,omitempty" dynamodbav:"shelterId,omitempty"`
	ClaimedAt        string `json:"claimedAt,omitempty" dynamodbav:"claimedAt,omitempty"`
	DeliveredAt      string `json:"deliveredAt,omitempty" dynamodbav:"deliveredAt,omitempty"`
	NeedsVersionSeen int    `json:"needsVersionSeen,omitempty" dynamodbav:"needsVersionSeen,omitempty"`
	Version          int    `json:"version" dynamodbav:"version"`
}

// State is everything the dashboard shows.
type State struct {
	Points   []Point   `json:"points"`
	Bundles  []Bundle  `json:"bundles"`
	Shelters []Shelter `json:"shelters"`
}

// Delivery is the result of delivering a bundle: the bundle and the shelter's new needs.
type Delivery struct {
	Bundle  Bundle  `json:"bundle"`
	Shelter Shelter `json:"shelter"`
}
