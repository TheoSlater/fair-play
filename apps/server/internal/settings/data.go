package settings

// Data settings: how long Fair Play keeps history that names people
// (docs/generalisation/hardening.md). Admin-only. 0 keeps it for good, which
// is what every instance did before these settings existed.
const (
	RetentionPlays    = "retention.plays"
	RetentionRequests = "retention.requests"
	RetentionLikes    = "retention.likes"
	RetentionLogs     = "retention.logs"
)

// MaxRetentionDays is the longest retention that can be set: ten years.
const MaxRetentionDays = 3650

func dataDefinitions() []Definition {
	return []Definition{
		{Key: RetentionPlays, Kind: KindInt, Scope: Admin, Label: "Keep play history",
			Description: "Days of plays and playback events. Stats and Track Record only cover what is kept. 0 keeps everything.",
			Default:     0, Min: 0, Max: MaxRetentionDays},
		{Key: RetentionRequests, Kind: KindInt, Scope: Admin, Label: "Keep requests",
			Description: "Days of past requests. 0 keeps everything.", Default: 0, Min: 0, Max: MaxRetentionDays},
		{Key: RetentionLikes, Kind: KindInt, Scope: Admin, Label: "Keep likes",
			Description: "Days a like counts. 0 keeps them until they are taken back.", Default: 0, Min: 0, Max: MaxRetentionDays},
		{Key: RetentionLogs, Kind: KindInt, Scope: Admin, Label: "Keep server logs",
			Description: "Days of request and error logs.", Default: 5, Min: 1, Max: 365},
	}
}
