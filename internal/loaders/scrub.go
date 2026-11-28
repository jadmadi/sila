package loaders

import "regexp"

// Cloudflare identifiers copied from wrangler.jsonc/TOML output must not reach
// the fact ledger. The placeholders match the gate sentry so a scrubbed snippet
// keeps the schema visible without carrying a live credential.
const (
	scrubbedCFAccountID  = "<CLOUDFLARE_ACCOUNT_ID>"
	scrubbedCFDatabaseID = "00000000-0000-0000-0000-000000000000"
)

var (
	cfJSONDatabaseRE = regexp.MustCompile(`(?i)("database_id"\s*:\s*")[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}(")`)
	cfTOMLDatabaseRE = regexp.MustCompile(`(?i)(\bdatabase_id\s*=\s*")[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}(")`)
	cfJSONAccountRE  = regexp.MustCompile(`(?i)("account_id"\s*:\s*")[0-9a-f]{32}(")`)
	cfTOMLAccountRE  = regexp.MustCompile(`(?i)(\baccount_id\s*=\s*")[0-9a-f]{32}(")`)
)

// scrubCloudflareIDs masks D1 database UUIDs and 32-hex account IDs quoted in
// JSON or TOML snippets. It runs before the generic secret rules so a
// transcript that quotes wrangler configuration ingests without a residual
// credential.
func scrubCloudflareIDs(text string) string {
	text = cfJSONDatabaseRE.ReplaceAllString(text, "${1}"+scrubbedCFDatabaseID+"${2}")
	text = cfTOMLDatabaseRE.ReplaceAllString(text, "${1}"+scrubbedCFDatabaseID+"${2}")
	text = cfJSONAccountRE.ReplaceAllString(text, "${1}"+scrubbedCFAccountID+"${2}")
	text = cfTOMLAccountRE.ReplaceAllString(text, "${1}"+scrubbedCFAccountID+"${2}")
	return text
}
