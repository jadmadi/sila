package loaders

import (
	"strings"
	"testing"
)

func TestScrubSecretsCloudflareIDs(t *testing.T) {
	const account = "a1b2c3d4e5f6a1b2c3d4e5f6a1b2c3d4"
	const database = "12345678-1234-1234-1234-123456789abc"
	json := `{"account_id": "` + account + `", "d1_databases": [{"database_id": "` + database + `"}]}`
	toml := "account_id = \"" + account + "\"\ndatabase_id = \"" + database + "\"\n"

	for name, in := range map[string]string{"json": json, "toml": toml} {
		out := ScrubSecrets(in)
		if strings.Contains(out, account) {
			t.Errorf("%s: account id survived: %s", name, out)
		}
		if strings.Contains(out, database) {
			t.Errorf("%s: database id survived: %s", name, out)
		}
		if !strings.Contains(out, scrubbedCFAccountID) {
			t.Errorf("%s: missing account placeholder: %s", name, out)
		}
		if !strings.Contains(out, scrubbedCFDatabaseID) {
			t.Errorf("%s: missing database placeholder: %s", name, out)
		}
	}
}

func TestScrubSecretsLeavesUnrelatedIDsAlone(t *testing.T) {
	in := `{"name": "worker", "database_id": "not-a-uuid"}`
	out := ScrubSecrets(in)
	if !strings.Contains(out, "not-a-uuid") {
		t.Fatalf("unrelated value was altered: %s", out)
	}
}
