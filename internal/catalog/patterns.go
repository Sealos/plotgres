package catalog

// realDay matches the days that exist from the year 1 to 9999, without 30 February and with
// 29 February only in leap years.
const realDay = `(?!0000)(?:[0-9]{4}-(?:(?:0[1-9]|1[0-2])-(?:0[1-9]|1[0-9]|2[0-8])|(?:0[13-9]|1[0-2])-(?:29|30)|(?:0[13578]|1[02])-31)` +
	`|(?:[0-9]{2}(?:0[48]|[2468][048]|[13579][26])|(?:[02468][048]|[13579][26])00)-02-29)`

// Regular expressions of PostgreSQL for the texts in JSON that are read as each type. The
// query builder reads values with them, and LoadJSONKeys suggests a type with them, so that
// a suggestion never promises more than the reading keeps. The first group is what is cast.
// They have no backslash, which would need another form of literals.
//
// A number has at most 255 digits on each side of the point: numeric has a limit too. A day
// can be followed by a time, which is left out. Words such as "today" are no dates.
const (
	NumberPattern    = `^ *([+-]?(?:[0-9]{1,255}[.]?[0-9]{0,255}|[.][0-9]{1,255})(?:[eE][+-]?[0-9]{1,3})?) *$`
	BooleanPattern   = `(?i)^ *(true|false|yes|no|on|off|t|f|y|n|1|0) *$`
	DatePattern      = `^ *(` + realDay + `)(?:[Tt ][0-9]{2}:.*)?$`
	TimestampPattern = `^ *(` + realDay + `(?:[Tt ](?:[01][0-9]|2[0-3]):[0-5][0-9](?::[0-5][0-9](?:[.][0-9]{1,9})?)?` +
		`(?: ?(?:[Zz]|[+-](?:0[0-9]|1[0-4])(?::?[0-5][0-9])?))?)?) *$`
)
