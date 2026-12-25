package service

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/w4jnl/vink/internal/db"
	"github.com/w4jnl/vink/internal/domain"
	"github.com/w4jnl/vink/internal/totp"
)

// inParallel runs fn n times at once and waits.
func inParallel(n int, fn func(i int)) {
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			fn(i)
		}()
	}
	close(start)
	wg.Wait()
}

func TestParallelCodesStayWithinTheLimit(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u, err := f.svc.CreateLocalUser(ctx, f.admin, "race", "", "Race", "a long password", false)
	if err != nil {
		t.Fatal(err)
	}
	sc := domain.Scope{UserID: u.ID, Actor: "user:race"}
	setup, err := f.svc.BeginTOTP(ctx, sc, "race")
	if err != nil {
		t.Fatal(err)
	}
	code := func(step int64) string {
		c, err := totp.CodeAt(setup.Secret, step)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	step := totp.Step(f.clock.Now())
	if _, err := f.svc.ConfirmTOTP(ctx, sc, code(step)); err != nil {
		t.Fatal(err)
	}
	id, err := f.svc.StartChallenge(ctx, u.ID, "", "", "/")
	if err != nil {
		t.Fatal(err)
	}
	var judged atomic.Int32
	inParallel(40, func(int) {
		if _, err := f.svc.CompleteChallenge(ctx, id, "000000x"); errors.Is(err, domain.ErrUnauthorized) || errors.Is(err, ErrCodeLocked) {
			judged.Add(1)
		}
	})
	if n := judged.Load(); n != ChallengeAttempts {
		t.Errorf("%d guesses were judged, want %d", n, ChallengeAttempts)
	}
	// one code, many challenges: it signs in once
	ids := make([]string, 8)
	for i := range ids {
		if ids[i], err = f.svc.StartChallenge(ctx, u.ID, "", "", "/"); err != nil {
			t.Fatal(err)
		}
	}
	var in atomic.Int32
	inParallel(len(ids), func(i int) {
		if _, err := f.svc.CompleteChallenge(ctx, ids[i], code(step+1)); err == nil {
			in.Add(1)
		}
	})
	if in.Load() != 1 {
		t.Errorf("one code signed in %d times", in.Load())
	}
}

func TestLastOwnerAndAdminSurviveParallelDemotions(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var ids []string
	for _, name := range []string{"o1", "o2"} {
		u, err := f.svc.CreateLocalUser(ctx, f.admin, name, "", name, "a long password", true)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, u.ID)
	}
	org, err := f.svc.CreateOrg(ctx, f.admin, "raced", "Raced")
	if err != nil {
		t.Fatal(err)
	}
	owners := func() int {
		n := 0
		for _, id := range ids {
			ms, err := f.svc.MembershipsForUser(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range ms {
				if m.OrgID == org.ID && m.Role == domain.RoleOwner {
					n++
				}
			}
		}
		return n
	}
	for range 10 {
		for _, id := range ids {
			if err := f.svc.SetMembership(ctx, f.admin, id, org.ID, domain.RoleOwner); err != nil {
				t.Fatal(err)
			}
		}
		inParallel(2, func(i int) { _ = f.svc.SetMembership(ctx, f.admin, ids[i], org.ID, domain.RoleViewer) })
		if owners() != 1 {
			t.Fatalf("%d owners left, want 1", owners())
		}
	}
	inParallel(2, func(i int) { _ = f.svc.SetInstanceAdmin(ctx, f.admin, []string{"o1", "o2"}[i], false) })
	inParallel(2, func(i int) { _ = f.svc.SetUserDisabled(ctx, f.admin, ids[i], true) })
	if n, err := f.svc.db.Read().CountActiveInstanceAdmins(ctx); err != nil || n < 1 {
		t.Fatalf("%d active instance admins left (%v)", n, err)
	}
}

// A key revoked by another process (vink admin on the host) stops at once,
// although this one has it cached.
func TestRevokedElsewhereStopsACachedKey(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	k, token, err := f.svc.CreateAPIKey(ctx, f.member, "ci", domain.AccessRO)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.VerifyAPIKey(ctx, token); err != nil {
		t.Fatal(err)
	}
	now := domain.Millis(f.clock.Now())
	if _, err := f.svc.db.Write().RevokeAPIKey(ctx, db.RevokeAPIKeyParams{RevokedAt: &now, ProjectID: &f.project.ID, ID: k.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.VerifyAPIKey(ctx, token); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("a revoked key: %v", err)
	}
}

func TestOnlyOwnersChangeAnOwner(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var ids []string
	for _, name := range []string{"o1", "o2"} {
		u, err := f.svc.CreateLocalUser(ctx, f.admin, name, "", name, "a long password", false)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.svc.SetMembership(ctx, f.admin, u.ID, f.org.ID, domain.RoleOwner); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, u.ID)
	}
	refused := func(err error) bool {
		var ve *domain.ValidationError
		return errors.As(err, &ve)
	}
	as := func(r domain.Role) domain.Scope { return domain.Scope{OrgID: f.org.ID, Role: r, Actor: "user:x"} }
	if err := f.svc.SetMembership(ctx, as(domain.RoleAdmin), ids[0], f.org.ID, domain.RoleViewer); !refused(err) {
		t.Errorf("an admin demotes an owner: %v", err)
	}
	if err := f.svc.RemoveMembership(ctx, as(domain.RoleAdmin), ids[0], f.org.ID); !refused(err) {
		t.Errorf("an admin removes an owner: %v", err)
	}
	if err := f.svc.SetMembership(ctx, as(domain.RoleOwner), ids[0], f.org.ID, domain.RoleViewer); err != nil {
		t.Errorf("an owner demotes an owner: %v", err)
	}
	if err := f.svc.RemoveMembership(ctx, as(domain.RoleAdmin), ids[0], f.org.ID); err != nil {
		t.Errorf("an admin removes a viewer: %v", err)
	}
}
