package discord6i

import "strings"

// The palette and illustrated home base are presentation metadata, not auction data.
type FranchiseBrand struct {
	Code, Name, Slogan, Home, Source string
	Color                            int
}

var franchiseBrands = map[string]FranchiseBrand{
	"PBKS": {"PBKS", "Punjab Kings", "Sadda Punjab", "Mullanpur", "https://www.iplt20.com/teams/punjab-kings", 0xD71932},
	"CSK":  {"CSK", "Chennai Super Kings", "Whistle Podu", "Chepauk", "https://www.iplt20.com/teams/chennai-super-kings", 0xEAB600},
	"MI":   {"MI", "Mumbai Indians", "One Family", "Wankhede", "https://www.iplt20.com/teams/mumbai-indians", 0x1260AD},
	"RCB":  {"RCB", "Royal Challengers Bengaluru", "Play Bold", "Chinnaswamy", "https://www.iplt20.com/teams/royal-challengers-bengaluru", 0xCB263B},
	"LSG":  {"LSG", "Lucknow Super Giants", "Super Giants", "Ekana", "https://www.iplt20.com/teams/lucknow-super-giants", 0x167FB1},
	"SRH":  {"SRH", "Sunrisers Hyderabad", "Orange Army", "Uppal", "https://www.iplt20.com/teams/sunrisers-hyderabad", 0xEA591C},
	"KKR":  {"KKR", "Kolkata Knight Riders", "Korbo Lorbo Jeetbo", "Eden Gardens", "https://www.iplt20.com/teams/kolkata-knight-riders", 0x644393},
	"RR":   {"RR", "Rajasthan Royals", "Halla Bol", "Jaipur", "https://www.iplt20.com/teams/rajasthan-royals", 0xE54491},
	"DC":   {"DC", "Delhi Capitals", "Capitals", "Arun Jaitley", "https://www.iplt20.com/teams/delhi-capitals", 0x2858B5},
	"GT":   {"GT", "Gujarat Titans", "Aava De", "Motera", "https://www.iplt20.com/teams/gujarat-titans", 0x253A60},
}

func brand(code string) (FranchiseBrand, bool) {
	b, ok := franchiseBrands[strings.ToUpper(code)]
	return b, ok
}
