package common

import (
	"testing"
)

func TestVersion_GetGitCommit(t *testing.T) {
	commit := GetGitCommit()
	if commit == "" {
		t.Errorf("Expected non-empty git commit, got empty string")
	}

	_ = GetCommitTime()
	_ = IsDirty()
}
