package contractkit

import (
	"errors"
	"strings"
	"testing"
)

func TestVerifyRefreshOwnershipPositive(t *testing.T) {
	var revA, revB int64 = 1, 10
	spec := RefreshContractSpec{
		ActionEmittedSignals: []string{"items.created", "items.deleted", "settings.updated"},
		SubscribedSignals:    []string{"settings.updated", "items.created", "items.deleted"},
		Entrypoints: []RefreshEntrypoint{
			{
				Name:        "items-panel-refresh",
				Trigger:     func() error { revA++; return nil },
				ReadVersion: func() (int64, error) { return revA, nil },
			},
			{
				Name:        "settings-panel-refresh",
				Trigger:     func() error { revB += 2; return nil },
				ReadVersion: func() (int64, error) { return revB, nil },
			},
		},
	}
	if err := VerifyRefreshOwnership(spec); err != nil {
		t.Fatalf("complete refresh ownership should pass, got: %v", err)
	}
}

func TestVerifyRefreshOwnershipNegativeProofs(t *testing.T) {
	t.Run("catches emitted-but-unsubscribed signal", func(t *testing.T) {
		var rev int64
		err := VerifyRefreshOwnership(RefreshContractSpec{
			ActionEmittedSignals: []string{"items.created", "items.renamed"},
			SubscribedSignals:    []string{"items.created"},
			Entrypoints: []RefreshEntrypoint{
				{
					Name:        "list-refresh",
					Trigger:     func() error { rev++; return nil },
					ReadVersion: func() (int64, error) { return rev, nil },
				},
			},
		})
		if err == nil || !strings.Contains(err.Error(), "items.renamed") {
			t.Fatalf("expected unsubscribed signal items.renamed error, got: %v", err)
		}
	})

	t.Run("catches orphan subscribed-but-never-emitted signal", func(t *testing.T) {
		var rev int64
		err := VerifyRefreshOwnership(RefreshContractSpec{
			ActionEmittedSignals: []string{"items.created"},
			SubscribedSignals:    []string{"items.created", "legacy.ghost"},
			Entrypoints: []RefreshEntrypoint{
				{
					Name:        "list-refresh",
					Trigger:     func() error { rev++; return nil },
					ReadVersion: func() (int64, error) { return rev, nil },
				},
			},
		})
		if err == nil || !strings.Contains(err.Error(), "legacy.ghost") {
			t.Fatalf("expected dead subscription legacy.ghost error, got: %v", err)
		}
	})

	t.Run("catches silent no-op refresh handler", func(t *testing.T) {
		var rev int64 = 5
		err := VerifyRefreshOwnership(RefreshContractSpec{
			ActionEmittedSignals: []string{"items.created"},
			SubscribedSignals:    []string{"items.created"},
			Entrypoints: []RefreshEntrypoint{
				{
					Name:        "silent-noop-handler",
					Trigger:     func() error { return nil },
					ReadVersion: func() (int64, error) { return rev, nil },
				},
			},
		})
		if err == nil || !strings.Contains(err.Error(), "silent-noop-handler") {
			t.Fatalf("expected silent no-op handler error, got: %v", err)
		}
	})

	t.Run("propagates trigger failure fast", func(t *testing.T) {
		err := VerifyRefreshOwnership(RefreshContractSpec{
			ActionEmittedSignals: []string{"items.created"},
			SubscribedSignals:    []string{"items.created"},
			Entrypoints: []RefreshEntrypoint{
				{
					Name:        "broken-handler",
					Trigger:     func() error { return errors.New("db closed") },
					ReadVersion: func() (int64, error) { return 1, nil },
				},
			},
		})
		if err == nil || !strings.Contains(err.Error(), "broken-handler") {
			t.Fatalf("expected broken-handler failure, got: %v", err)
		}
	})
}
