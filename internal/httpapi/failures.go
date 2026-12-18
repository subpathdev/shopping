package httpapi

// These functions map an error status to the generated response type of each
// account operation. The types differ per operation, so the switches are
// written out; they are ordinary code, not generated.

import (
	"net/http"

	"github.com/subpathdev/shopping/internal/httpapi/gen"
)

func failGetMe(status int, msg string) gen.GetMeResponseObject {
	switch status {
	case http.StatusUnauthorized:
		return gen.GetMe401JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}
	}
	return gen.GetMe500JSONResponse{Error: msg}
}

func failUpdateMe(status int, msg string) gen.UpdateMeResponseObject {
	switch status {
	case http.StatusBadRequest:
		return gen.UpdateMe400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}
	case http.StatusUnauthorized:
		return gen.UpdateMe401JSONResponse{Error: msg}
	case http.StatusForbidden:
		return gen.UpdateMe403JSONResponse{Error: msg}
	}
	return gen.UpdateMe500JSONResponse{Error: msg}
}

func failListMembers(status int, msg string) gen.ListMembersResponseObject {
	switch status {
	case http.StatusUnauthorized:
		return gen.ListMembers401JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}
	case http.StatusForbidden:
		return gen.ListMembers403JSONResponse{Error: msg}
	}
	return gen.ListMembers500JSONResponse{Error: msg}
}

func failRemoveMember(status int, msg string) gen.RemoveMemberResponseObject {
	switch status {
	case http.StatusBadRequest:
		return gen.RemoveMember400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}
	case http.StatusUnauthorized:
		return gen.RemoveMember401JSONResponse{Error: msg}
	case http.StatusForbidden:
		return gen.RemoveMember403JSONResponse{Error: msg}
	case http.StatusNotFound:
		return gen.RemoveMember404JSONResponse{Error: msg}
	}
	return gen.RemoveMember500JSONResponse{Error: msg}
}

func failListInvites(status int, msg string) gen.ListInvitesResponseObject {
	switch status {
	case http.StatusUnauthorized:
		return gen.ListInvites401JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}
	case http.StatusForbidden:
		return gen.ListInvites403JSONResponse{Error: msg}
	}
	return gen.ListInvites500JSONResponse{Error: msg}
}

func failCreateInvite(status int, msg string) gen.CreateInviteResponseObject {
	switch status {
	case http.StatusBadRequest:
		return gen.CreateInvite400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}
	case http.StatusUnauthorized:
		return gen.CreateInvite401JSONResponse{Error: msg}
	case http.StatusForbidden:
		return gen.CreateInvite403JSONResponse{Error: msg}
	}
	return gen.CreateInvite500JSONResponse{Error: msg}
}

func failRevokeInvite(status int, msg string) gen.RevokeInviteResponseObject {
	switch status {
	case http.StatusUnauthorized:
		return gen.RevokeInvite401JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}
	case http.StatusForbidden:
		return gen.RevokeInvite403JSONResponse{Error: msg}
	case http.StatusNotFound:
		return gen.RevokeInvite404JSONResponse{Error: msg}
	}
	return gen.RevokeInvite500JSONResponse{Error: msg}
}

func failRedeemInvite(status int, msg string) gen.RedeemInviteResponseObject {
	switch status {
	case http.StatusBadRequest:
		return gen.RedeemInvite400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}
	case http.StatusUnauthorized:
		return gen.RedeemInvite401JSONResponse{Error: msg}
	}
	return gen.RedeemInvite500JSONResponse{Error: msg}
}

func failDeleteHousehold(status int, msg string) gen.DeleteHouseholdResponseObject {
	switch status {
	case http.StatusBadRequest:
		return gen.DeleteHousehold400JSONResponse{ErrorJSONResponse: gen.ErrorJSONResponse{Error: msg}}
	case http.StatusUnauthorized:
		return gen.DeleteHousehold401JSONResponse{Error: msg}
	case http.StatusForbidden:
		return gen.DeleteHousehold403JSONResponse{Error: msg}
	}
	return gen.DeleteHousehold500JSONResponse{Error: msg}
}
