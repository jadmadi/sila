package goals

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCreateVerificationContract(t *testing.T) {
	dir := t.TempDir()
	slug := "test-contract-goal"
	goalDir := filepath.Join(dir, "goals", slug)
	if err := os.MkdirAll(goalDir, 0755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	testFile := filepath.Join(goalDir, "logic_test.go")
	if err := os.WriteFile(testFile, []byte("package test\n// test assertion\n"), 0644); err != nil {
		t.Fatalf("write test file: %v", err)
	}

	c, err := CreateVerificationContract(dir, "go test ./goals/"+slug+"/...", 120, 4, 0, []string{testFile})
	if err != nil {
		t.Fatalf("CreateVerificationContract failed: %v", err)
	}
	if c.Command != "go test ./goals/"+slug+"/..." {
		t.Errorf("unexpected command: %s", c.Command)
	}
	if c.TimeoutSeconds != 120 {
		t.Errorf("unexpected timeout: %d", c.TimeoutSeconds)
	}
	if c.MaxRounds != 4 {
		t.Errorf("unexpected max rounds: %d", c.MaxRounds)
	}
	if c.ContractHash == "" {
		t.Errorf("contract hash cannot be empty")
	}

	// Verify integrity passes on unmodified files
	if err := VerifyContractIntegrity(dir, c); err != nil {
		t.Fatalf("VerifyContractIntegrity failed on valid contract: %v", err)
	}
}

func TestVerifyContractIntegrity_TamperCommand(t *testing.T) {
	dir := t.TempDir()
	c, err := CreateVerificationContract(dir, "go test -race ./...", 60, 5, 0, nil)
	if err != nil {
		t.Fatalf("create contract: %v", err)
	}

	// Tamper command to weaken testing
	c.Command = "true"
	err = VerifyContractIntegrity(dir, c)
	if err == nil {
		t.Fatalf("expected VerifyContractIntegrity to fail after command tampering")
	}
}

func TestVerifyContractIntegrity_TamperTestFile(t *testing.T) {
	dir := t.TempDir()
	slug := "tamper-goal"
	goalDir := filepath.Join(dir, "goals", slug)
	_ = os.MkdirAll(goalDir, 0755)

	testPath := filepath.Join(goalDir, "unit_test.go")
	_ = os.WriteFile(testPath, []byte("func TestAssert(t *testing.T) { t.Fatal() }"), 0644)

	c, err := CreateVerificationContract(dir, "go test ./...", 60, 5, 0, []string{testPath})
	if err != nil {
		t.Fatalf("create contract: %v", err)
	}

	// Tamper test file: remove assertion to fake passing
	_ = os.WriteFile(testPath, []byte("func TestAssert(t *testing.T) { /* deleted assertion */ }"), 0644)

	err = VerifyContractIntegrity(dir, c)
	if err == nil {
		t.Fatalf("expected VerifyContractIntegrity to fail when test file content was modified")
	}
}

func TestSaveAndLoadContract(t *testing.T) {
	dir := t.TempDir()
	slug := "persistence-goal"
	goalDir := filepath.Join(dir, "goals", slug)
	_ = os.MkdirAll(goalDir, 0755)

	c, err := CreateVerificationContract(dir, "go test -v ./...", 90, 3, 0, nil)
	if err != nil {
		t.Fatalf("create contract: %v", err)
	}

	if err := SaveContract(dir, slug, c); err != nil {
		t.Fatalf("SaveContract failed: %v", err)
	}

	loaded, err := LoadContract(dir, slug)
	if err != nil {
		t.Fatalf("LoadContract failed: %v", err)
	}
	if loaded.Command != c.Command {
		t.Errorf("loaded command mismatch: %s vs %s", loaded.Command, c.Command)
	}
	if loaded.ContractHash != c.ContractHash {
		t.Errorf("loaded hash mismatch: %s vs %s", loaded.ContractHash, c.ContractHash)
	}
}

func TestParseEmbeddedContract(t *testing.T) {
	goalMd := `---
title: Embedded Contract Test
verification_command: "go test ./internal/store/..."
contract_hash: "a1b2c3d4"
contract_timeout: 45
max_rounds: 3
---
# Goal description
`
	c, err := parseEmbeddedContract(goalMd)
	if err != nil {
		t.Fatalf("parseEmbeddedContract failed: %v", err)
	}
	if c.Command != "go test ./internal/store/..." {
		t.Errorf("unexpected command: %s", c.Command)
	}
	if c.ContractHash != "a1b2c3d4" {
		t.Errorf("unexpected hash: %s", c.ContractHash)
	}
	if c.TimeoutSeconds != 45 {
		t.Errorf("unexpected timeout: %d", c.TimeoutSeconds)
	}
	if c.MaxRounds != 3 {
		t.Errorf("unexpected max rounds: %d", c.MaxRounds)
	}
}

func TestContractLoadVerified(t *testing.T) {
	t.Run("empty_slug_returns_nil", func(t *testing.T) {
		dir := t.TempDir()
		c, err := LoadVerifiedContract(dir, "   ")
		if err != nil || c != nil {
			t.Fatalf("LoadVerifiedContract empty slug = (%v, %v), want (nil, nil)", c, err)
		}
	})

	t.Run("missing_contract_returns_nil", func(t *testing.T) {
		dir := t.TempDir()
		slug := "no-contract-goal"
		goalDir := filepath.Join(dir, "goals", slug)
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte("# Goal: No Contract\n"), 0o644); err != nil {
			t.Fatalf("write goal.md: %v", err)
		}

		c, err := LoadVerifiedContract(dir, slug)
		if err != nil {
			t.Fatalf("LoadVerifiedContract missing contract error = %v, want nil", err)
		}
		if c != nil {
			t.Fatalf("LoadVerifiedContract missing contract = %+v, want nil", c)
		}
	})

	t.Run("valid_contract_json_passes", func(t *testing.T) {
		dir := t.TempDir()
		slug := "valid-contract-goal"
		goalDir := filepath.Join(dir, "goals", slug)
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		testPath := filepath.Join(goalDir, "check_test.go")
		if err := os.WriteFile(testPath, []byte("package check\n"), 0o644); err != nil {
			t.Fatalf("write test file: %v", err)
		}
		orig, err := CreateVerificationContract(dir, "go test ./...", 60, 3, 0, []string{testPath})
		if err != nil {
			t.Fatalf("CreateVerificationContract: %v", err)
		}
		if err := SaveContract(dir, slug, orig); err != nil {
			t.Fatalf("SaveContract: %v", err)
		}

		got, err := LoadVerifiedContract(dir, slug)
		if err != nil {
			t.Fatalf("LoadVerifiedContract valid contract error = %v", err)
		}
		if got == nil || got.Command != orig.Command || got.ContractHash != orig.ContractHash {
			t.Fatalf("LoadVerifiedContract valid contract = %+v, want %+v", got, orig)
		}
	})

	t.Run("valid_embedded_contract_passes", func(t *testing.T) {
		dir := t.TempDir()
		slug := "embedded-valid-goal"
		goalDir := filepath.Join(dir, "goals", slug)
		if err := os.MkdirAll(goalDir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		hash, err := ComputeContractHash(dir, "go test ./internal/goals", nil)
		if err != nil {
			t.Fatalf("ComputeContractHash: %v", err)
		}
		goalMD := "---\nverification_command: \"go test ./internal/goals\"\ncontract_hash: \"" + hash + "\"\ncontract_timeout: 45\n---\n# Goal\n"
		if err := os.WriteFile(filepath.Join(goalDir, "goal.md"), []byte(goalMD), 0o644); err != nil {
			t.Fatalf("write goal.md: %v", err)
		}

		got, err := LoadVerifiedContract(dir, slug)
		if err != nil {
			t.Fatalf("LoadVerifiedContract embedded contract error = %v", err)
		}
		if got == nil || got.Command != "go test ./internal/goals" || got.ContractHash != hash {
			t.Fatalf("LoadVerifiedContract embedded contract = %+v", got)
		}
	})

	t.Run("tampered_and_malformed_contracts_fail_closed", func(t *testing.T) {
		cases := []struct {
			name  string
			setup func(t *testing.T, dir, slug string)
		}{
			{
				name: "tampered_hash",
				setup: func(t *testing.T, dir, slug string) {
					c, err := CreateVerificationContract(dir, "go test ./...", 60, 3, 0, nil)
					if err != nil {
						t.Fatalf("CreateVerificationContract: %v", err)
					}
					c.ContractHash = "deadbeef00000000000000000000000000000000000000000000000000000000"
					if err := SaveContract(dir, slug, c); err != nil {
						t.Fatalf("SaveContract: %v", err)
					}
				},
			},
			{
				name: "tampered_command",
				setup: func(t *testing.T, dir, slug string) {
					c, err := CreateVerificationContract(dir, "go test ./...", 60, 3, 0, nil)
					if err != nil {
						t.Fatalf("CreateVerificationContract: %v", err)
					}
					c.Command = "true"
					if err := SaveContract(dir, slug, c); err != nil {
						t.Fatalf("SaveContract: %v", err)
					}
				},
			},
			{
				name: "tampered_test_file",
				setup: func(t *testing.T, dir, slug string) {
					testPath := filepath.Join(dir, "goals", slug, "bound_test.go")
					if err := os.WriteFile(testPath, []byte("package bound\n// original\n"), 0o644); err != nil {
						t.Fatalf("write test file: %v", err)
					}
					c, err := CreateVerificationContract(dir, "go test ./...", 60, 3, 0, []string{testPath})
					if err != nil {
						t.Fatalf("CreateVerificationContract: %v", err)
					}
					if err := SaveContract(dir, slug, c); err != nil {
						t.Fatalf("SaveContract: %v", err)
					}
					if err := os.WriteFile(testPath, []byte("package bound\n// tampered\n"), 0o644); err != nil {
						t.Fatalf("tamper test file: %v", err)
					}
				},
			},
			{
				name: "malformed_json",
				setup: func(t *testing.T, dir, slug string) {
					if err := os.WriteFile(ContractPath(dir, slug), []byte("{not-json"), 0o644); err != nil {
						t.Fatalf("write malformed contract.json: %v", err)
					}
				},
			},
			{
				name: "empty_hash",
				setup: func(t *testing.T, dir, slug string) {
					if err := os.WriteFile(ContractPath(dir, slug), []byte(`{"command":"go test ./..."}`), 0o644); err != nil {
						t.Fatalf("write empty hash contract.json: %v", err)
					}
				},
			},
		}

		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				dir := t.TempDir()
				slug := "reject-" + tc.name
				if err := os.MkdirAll(filepath.Join(dir, "goals", slug), 0o755); err != nil {
					t.Fatalf("mkdir: %v", err)
				}
				tc.setup(t, dir, slug)
				got, err := LoadVerifiedContract(dir, slug)
				if err == nil {
					t.Fatalf("LoadVerifiedContract(%s) succeeded with %+v, want error", tc.name, got)
				}
				if got != nil {
					t.Fatalf("LoadVerifiedContract(%s) returned non-nil contract %+v on error", tc.name, got)
				}
			})
		}
	})
}
