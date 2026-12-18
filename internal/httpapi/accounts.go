package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/subpathdev/shopping/internal/httpapi/gen"
	"github.com/subpathdev/shopping/internal/shopping"
)

// me is the account of the call in the wire type. A member has a household; an
// account that has none yet is only known by its identity.
func (s *server) me(ctx context.Context) (gen.Me, error) {
	if c, ok := shopping.CallerFrom(ctx); ok {
		m, h := c.Member(), c.Household()
		out := gen.Me{Subject: m.Subject().String(), Name: m.Name(), Member: true, Role: ptrTo(gen.MeRole(m.Role().String()))}
		id := m.ID().Int64()
		out.MemberId = &id
		if !m.Language().IsZero() {
			l := m.Language().String()
			out.Language = &l
		}
		out.Household = &gen.Household{Id: h.ID().Int64(), Name: h.Name(), DefaultLanguage: h.DefaultLanguage().String()}
		return out, nil
	}
	id, ok := shopping.IdentityFrom(ctx)
	if !ok {
		return gen.Me{}, shopping.ErrUnauthenticated
	}
	return gen.Me{Subject: id.Subject.String(), Name: id.Name, Member: false}, nil
}

func ptrTo[T any](v T) *T { return &v }

func (s *server) GetMe(ctx context.Context, _ gen.GetMeRequestObject) (gen.GetMeResponseObject, error) {
	out, err := s.me(ctx)
	if err != nil {
		status, msg := s.failure("get_me", err)
		return failGetMe(status, msg), nil
	}
	return gen.GetMe200JSONResponse(out), nil
}

func (s *server) UpdateMe(ctx context.Context, req gen.UpdateMeRequestObject) (gen.UpdateMeResponseObject, error) {
	fail := func(err error) (gen.UpdateMeResponseObject, error) {
		status, msg := s.failure("update_me", err)
		return failUpdateMe(status, msg), nil
	}
	if req.Body == nil {
		return failUpdateMe(http.StatusBadRequest, "the body is missing"), nil
	}
	var u shopping.ProfileChanges
	u.Name = req.Body.Name
	if req.Body.Language != nil {
		l := shopping.Language{}
		if *req.Body.Language != "" {
			var err error
			if l, err = shopping.ParseLanguage(*req.Body.Language); err != nil {
				return fail(err)
			}
		}
		u.Language = &l
	}
	m, err := s.acc.UpdateProfile(ctx, u)
	if err != nil {
		return fail(err)
	}
	// Answer with the account as it is now: the caller in ctx is the old one.
	c, err := shopping.NewCaller(m, callerHousehold(ctx))
	if err != nil {
		return fail(err)
	}
	out, err := s.me(shopping.WithCaller(ctx, c))
	if err != nil {
		return fail(err)
	}
	return gen.UpdateMe200JSONResponse(out), nil
}

func callerHousehold(ctx context.Context) shopping.Household {
	c, _ := shopping.CallerFrom(ctx)
	return c.Household()
}

func (s *server) ListMembers(ctx context.Context, _ gen.ListMembersRequestObject) (gen.ListMembersResponseObject, error) {
	members, err := s.acc.Members(ctx)
	if err != nil {
		status, msg := s.failure("list_members", err)
		return failListMembers(status, msg), nil
	}
	c, _ := shopping.CallerFrom(ctx)
	out := gen.MemberList{Members: make([]gen.Member, 0, len(members))}
	for _, m := range members {
		wm := gen.Member{Id: m.ID().Int64(), Name: m.Name(), Role: gen.MemberRole(m.Role().String()), JoinedAt: m.JoinedAt(), You: m.ID() == c.Member().ID()}
		if !m.Language().IsZero() {
			l := m.Language().String()
			wm.Language = &l
		}
		out.Members = append(out.Members, wm)
	}
	return gen.ListMembers200JSONResponse(out), nil
}

func (s *server) RemoveMember(ctx context.Context, req gen.RemoveMemberRequestObject) (gen.RemoveMemberResponseObject, error) {
	id, err := shopping.ParseMemberID(req.Id)
	if err == nil {
		err = s.acc.RemoveMember(ctx, id)
	}
	if err != nil {
		status, msg := s.failure("remove_member", err)
		return failRemoveMember(status, msg), nil
	}
	return gen.RemoveMember204Response{}, nil
}

func wireInvite(i shopping.Invite) gen.Invite {
	return gen.Invite{Id: i.ID(), Kind: gen.InviteKind(i.Kind().String()), CreatedAt: i.CreatedAt(), ExpiresAt: i.ExpiresAt()}
}

func (s *server) ListInvites(ctx context.Context, _ gen.ListInvitesRequestObject) (gen.ListInvitesResponseObject, error) {
	invites, err := s.acc.Invites(ctx)
	if err != nil {
		status, msg := s.failure("list_invites", err)
		return failListInvites(status, msg), nil
	}
	out := gen.InviteList{Invites: make([]gen.Invite, 0, len(invites))}
	for _, i := range invites {
		out.Invites = append(out.Invites, wireInvite(i))
	}
	return gen.ListInvites200JSONResponse(out), nil
}

func (s *server) CreateInvite(ctx context.Context, req gen.CreateInviteRequestObject) (gen.CreateInviteResponseObject, error) {
	if req.Body == nil {
		return failCreateInvite(http.StatusBadRequest, "the body is missing"), nil
	}
	kind, err := shopping.ParseInviteKind(string(req.Body.Kind))
	var created shopping.CreatedInvite
	if err == nil {
		created, err = s.acc.CreateInvite(ctx, kind)
	}
	if err != nil {
		status, msg := s.failure("create_invite", err)
		return failCreateInvite(status, msg), nil
	}
	i := wireInvite(created.Invite)
	s.log.Info("invite created", "kind", kind.String(), "expires", created.Invite.ExpiresAt().Format(time.RFC3339))
	return gen.CreateInvite200JSONResponse{Id: i.Id, Kind: gen.CreatedInviteKind(i.Kind), CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, Code: created.Code.Value()}, nil
}

func (s *server) RevokeInvite(ctx context.Context, req gen.RevokeInviteRequestObject) (gen.RevokeInviteResponseObject, error) {
	if err := s.acc.RevokeInvite(ctx, req.Id); err != nil {
		status, msg := s.failure("revoke_invite", err)
		return failRevokeInvite(status, msg), nil
	}
	return gen.RevokeInvite204Response{}, nil
}

func (s *server) RedeemInvite(ctx context.Context, req gen.RedeemInviteRequestObject) (gen.RedeemInviteResponseObject, error) {
	fail := func(err error) (gen.RedeemInviteResponseObject, error) {
		status, msg := s.failure("redeem_invite", err)
		return failRedeemInvite(status, msg), nil
	}
	id, ok := shopping.IdentityFrom(ctx)
	if !ok || req.Body == nil {
		return fail(shopping.ErrUnauthenticated)
	}
	code, err := shopping.ParseInviteCode(req.Body.Code)
	if err != nil {
		return fail(err)
	}
	c, err := s.acc.Join(ctx, id, code)
	if err != nil {
		return fail(err)
	}
	out, err := s.me(shopping.WithCaller(ctx, c))
	if err != nil {
		return fail(err)
	}
	s.log.Info("invite redeemed")
	return gen.RedeemInvite200JSONResponse(out), nil
}

func (s *server) DeleteHousehold(ctx context.Context, req gen.DeleteHouseholdRequestObject) (gen.DeleteHouseholdResponseObject, error) {
	if !req.Params.Confirm {
		return failDeleteHousehold(http.StatusBadRequest, "pass confirm=true: deleting the household deletes all its items and categories for good"), nil
	}
	if err := s.acc.DeleteHousehold(ctx); err != nil {
		status, msg := s.failure("delete_household", err)
		return failDeleteHousehold(status, msg), nil
	}
	s.log.Info("household deleted")
	return gen.DeleteHousehold204Response{}, nil
}
