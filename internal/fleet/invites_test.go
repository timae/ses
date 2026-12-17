package fleet

import (
	"net/http"
	"testing"
)

type joinResponse struct {
	User   User   `json:"user"`
	APIKey string `json:"api_key"`
}

func TestInviteJoinFlow(t *testing.T) {
	ts, _ := newTestServer(t)

	// Bootstrap: the server admin token invites the first admin.
	var inv struct{ Code string }
	if c := request(t, "POST", ts.URL+"/v1/invites", adminToken, inviteRequest{Email: "Tim@Example.com", Admin: true}, &inv); c != http.StatusCreated {
		t.Fatalf("admin-token invite: %d", c)
	}
	var tim joinResponse
	if c := request(t, "POST", ts.URL+"/v1/join", "", joinRequest{Code: inv.Code}, &tim); c != http.StatusCreated {
		t.Fatalf("join: %d", c)
	}
	if !tim.User.IsAdmin || tim.User.Email != "tim@example.com" || tim.APIKey == "" {
		t.Fatalf("unexpected joined user: %+v", tim)
	}

	// The code is single-use.
	if c := request(t, "POST", ts.URL+"/v1/join", "", joinRequest{Code: inv.Code}, nil); c != http.StatusForbidden {
		t.Errorf("second join with same code: %d, want 403", c)
	}

	// The new admin invites a member with their own key.
	if c := request(t, "POST", ts.URL+"/v1/invites", tim.APIKey, inviteRequest{Email: "sam@example.com"}, &inv); c != http.StatusCreated {
		t.Fatalf("admin-user invite: %d", c)
	}
	var sam joinResponse
	if c := request(t, "POST", ts.URL+"/v1/join", "", joinRequest{Code: inv.Code}, &sam); c != http.StatusCreated {
		t.Fatalf("sam join: %d", c)
	}
	if sam.User.IsAdmin {
		t.Error("member invite produced an admin")
	}

	// Members can't invite.
	if c := request(t, "POST", ts.URL+"/v1/invites", sam.APIKey, inviteRequest{Email: "x@example.com"}, nil); c != http.StatusUnauthorized {
		t.Errorf("member invite: %d, want 401", c)
	}

	// Re-inviting an existing person rotates their key: the old one stops working.
	request(t, "POST", ts.URL+"/v1/invites", tim.APIKey, inviteRequest{Email: "sam@example.com"}, &inv)
	var sam2 joinResponse
	if c := request(t, "POST", ts.URL+"/v1/join", "", joinRequest{Code: inv.Code}, &sam2); c != http.StatusCreated {
		t.Fatalf("re-join: %d", c)
	}
	if c := request(t, "GET", ts.URL+"/v1/me", sam.APIKey, nil, nil); c != http.StatusUnauthorized {
		t.Errorf("old key after re-invite: %d, want 401", c)
	}
	var me User
	if c := request(t, "GET", ts.URL+"/v1/me", sam2.APIKey, nil, &me); c != http.StatusOK || me.Email != "sam@example.com" {
		t.Errorf("new key /v1/me: %d %+v", c, me)
	}
}

func TestExpiredInviteIsRejected(t *testing.T) {
	store := openTestStore(t)
	code, err := store.CreateInvite("a@example.com", false, "test", -1) // negative → default TTL
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.exec("UPDATE invites SET expires_at = ?", "2000-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.RedeemInvite(code, "", 0); err != ErrInviteInvalid {
		t.Fatalf("expired invite: err = %v, want ErrInviteInvalid", err)
	}
}

func TestCanonicalRepoAndAllowlist(t *testing.T) {
	same := []string{
		"git@github.com:Acme/Widget.git",
		"https://github.com/acme/widget",
		"https://user:tok@github.com/acme/widget.git/",
		"ssh://git@github.com:22/acme/widget.git",
	}
	for _, u := range same {
		if got := CanonicalRepo(u); got != "github.com/acme/widget" {
			t.Errorf("CanonicalRepo(%q) = %q", u, got)
		}
	}
	allow := []string{"git@github.com:acme/"}
	if !repoAllowed("https://github.com/acme/widget.git", allow) {
		t.Error("ssh org prefix should allow https repo in that org")
	}
	if repoAllowed("https://github.com/acmecorp/widget", allow) {
		t.Error("prefix must stop at a path boundary")
	}
	if !repoAllowed("git@github.com:acme/widget.git", []string{"https://github.com/acme/widget"}) {
		t.Error("exact repo in another URL form should match")
	}
}
