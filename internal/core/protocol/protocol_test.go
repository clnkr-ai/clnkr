package protocol

import "testing"

func TestTurnTypes(t *testing.T) {
	for _, turn := range []Turn{
		ActTurn{Bash: BashBatch{Commands: []BashAction{{Command: "ls"}}}},
		&ActTurn{Bash: BashBatch{Commands: []BashAction{{Command: "ls"}}}},
		ClarifyTurn{Question: "which dir?"},
		DoneTurn{Summary: "done"},
	} {
		turn.turn()
	}
}
