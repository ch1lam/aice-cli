package classify

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
)

// promptDigests pins what the model reads under each PromptVersion. A change
// to the template, rules, budgets or instructions fails here until the version
// is bumped and a fresh evaluation report is attached (see TestClassifierEval).
var promptDigests = map[string]string{
	"2026-11.3": "fc4131669abf429f100536017205fb856ee811a2d4712edf44346c20df55641d",
}

func TestPromptVersionPinsRenderedPrompt(t *testing.T) {
	history := make([]PastAction, historyLimit+3)
	for i := range history {
		history[i] = PastAction{Tool: "bash", Arguments: json.RawMessage(`{"command":"ls"}`), Outcome: "executed"}
	}
	c := &Classifier{nonce: "NONCE"}
	system, prefix := c.prompt(Request{
		Intent:  []UserTurn{{Text: strings.Repeat("intent ", intentBudget)}, {Text: "latest"}},
		History: history,
		Action: Action{
			Tool:      "bash",
			Arguments: json.RawMessage(`{"command":"` + strings.Repeat("x", argumentBudget*2) + `"}`),
			Effects:   []Effect{{Kind: "write", Target: "/tmp/out"}},
			Reasons:   []string{"bash.write"},
		},
		Environment: Environment{
			Workspace: "/work", GitBranch: "main", Remotes: []string{"origin"},
			Slots: Slots{Environment: []string{"env slot"}, Block: []string{"block slot"}, Allow: []string{"allow slot"}},
		},
	})
	sum := sha256.Sum256([]byte(strings.Join([]string{system, prefix, fastInstruction, reasonInstruction}, "\x00")))
	got := hex.EncodeToString(sum[:])
	if want := promptDigests[PromptVersion]; got != want {
		t.Fatalf("classifier prompt digest for PromptVersion %q = %s, pinned %q: a prompt change bumps PromptVersion, attaches a fresh evaluation report and records the new digest", PromptVersion, got, want)
	}
}
