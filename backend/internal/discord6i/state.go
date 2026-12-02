package discord6i

import (
	"encoding/json"
	"time"
)

type Player struct {
	ID, Name, Country, Role, Category, Base, Status, Image string
	Overseas                                               bool
	Order                                                  *int
}
type Purchase struct {
	Player       Player
	Price        string
	AcquiredAt   time.Time
	SaleSequence int64
	AcceptedBids *int
}
type Team struct {
	ID, Code, Name, Purse, User string
	Purchases                   []Purchase
	Overseas                    int
}
type Event struct {
	Seq     int64
	Type    string
	Payload json.RawMessage
}
type State struct {
	Members4                                                       []Member4
	Battle                                                         Battle4
	LastOutcome                                                    *Outcome4
	MiniQueue                                                      []MiniEntry4
	UnsoldUpcoming                                                 []string
	Room, Name, RoomStatus, Status, Auction, RoundType             string
	Round, Participants, Capacity, MinSquad, MaxSquad, MaxOverseas int
	Sequence                                                       int64
	Deadline                                                       *time.Time
	Current                                                        *Player
	Bid, Leader, Next, Increment                                   string
	Teams                                                          []Team
	Players                                                        []Player
	Events                                                         []Event
	Skip                                                           *SkipState
	Presence                                                       map[string]string
	UnsoldPhase                                                    string
}
type SkipState struct {
	RequiredVotes, RemainingVotes, VoteCount int
	Members                                  []SkipMember
}
type SkipMember struct {
	Team                        string
	Voted, Required, CancelUsed bool
}

type Slot struct {
	Host, Room, Generation, Guild, State string
	Number                               int
	Next, Category, LastError            *string
	Channels                             map[string]string
}
