package dto

import (
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/service"
)

func TestUsageLogFromServiceForUserRouteAccount(t *testing.T) {
	owner := int64(7)
	pseudonym := func(id int64) string { return "code" }

	own := &service.UsageLog{AccountID: 3, Account: &service.Account{ID: 3, Name: "mine", Platform: "openai", Type: "apikey", OwnerUserID: &owner}}
	got := UsageLogFromServiceForUser(own, 7, pseudonym)
	if got.AccountID != 3 || got.RouteAccount == nil || !got.RouteAccount.Mine || got.RouteAccount.Name != "mine" || got.RouteAccount.Code != "" {
		t.Fatalf("own account: %+v %+v", got.AccountID, got.RouteAccount)
	}

	other := &service.UsageLog{AccountID: 4, Account: &service.Account{ID: 4, Name: "secret", Platform: "openai", Type: "oauth"}}
	got = UsageLogFromServiceForUser(other, 7, pseudonym)
	if got.AccountID != 0 || got.RouteAccount.Mine || got.RouteAccount.Name != "" || got.RouteAccount.Code != "code" || got.RouteAccount.Platform != "openai" {
		t.Fatalf("other account: %+v %+v", got.AccountID, got.RouteAccount)
	}

	unloaded := &service.UsageLog{AccountID: 5}
	got = UsageLogFromServiceForUser(unloaded, 7, pseudonym)
	if got.AccountID != 0 || got.RouteAccount.Code != "code" {
		t.Fatalf("unloaded account: %+v %+v", got.AccountID, got.RouteAccount)
	}
}
