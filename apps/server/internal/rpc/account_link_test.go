package rpc_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"connectrpc.com/connect/v2"
	"connectrpc.com/connect/v2/connecthttp"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/apps/server/internal/identity"
	"github.com/mavioai/mavio/apps/server/internal/rpc"
	"github.com/mavioai/mavio/libs/core"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
	"github.com/mavioai/mavio/libs/store"
)

type fakeAccountLinkPlugin struct {
	polls atomic.Int32
}

func (f *fakeAccountLinkPlugin) ListAccountProviders(context.Context, *pluginv1.ListAccountProvidersRequest) (*pluginv1.ListAccountProvidersResponse, error) {
	return pluginv1.ListAccountProvidersResponse_builder{
		Providers: []*pluginv1.AccountProviderInfo{
			pluginv1.AccountProviderInfo_builder{
				Id:             proto.String("netease"),
				Name:           proto.String("NetEase Cloud Music"),
				Category:       proto.String("music"),
				SupportsShared: proto.Bool(true),
				Methods: []*pluginv1.AccountLoginMethod{
					pluginv1.AccountLoginMethod_builder{
						Id:   proto.String("qr"),
						Name: proto.String("QR Code"),
						Kind: pluginv1.AccountLoginMethodKind_ACCOUNT_LOGIN_METHOD_KIND_QR.Enum(),
					}.Build(),
				},
			}.Build(),
		},
	}.Build(), nil
}

func (f *fakeAccountLinkPlugin) StartAccountLogin(context.Context, *pluginv1.StartAccountLoginRequest) (*pluginv1.StartAccountLoginResponse, error) {
	return pluginv1.StartAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status:      pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PENDING.Enum(),
			State:       proto.String("secret-plugin-state"),
			PollAfterMs: proto.Int32(1000),
			Qr:          pluginv1.AccountLoginQR_builder{Content: proto.String("https://music.163.com/login?codekey=test")}.Build(),
		}.Build(),
	}.Build(), nil
}

func (f *fakeAccountLinkPlugin) PollAccountLogin(context.Context, *pluginv1.PollAccountLoginRequest) (*pluginv1.PollAccountLoginResponse, error) {
	if f.polls.Add(1) == 1 {
		return pluginv1.PollAccountLoginResponse_builder{
			Step: pluginv1.AccountLoginStep_builder{
				Status:         pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SCANNED.Enum(),
				State:          proto.String("secret-plugin-state"),
				PollAfterMs:    proto.Int32(1000),
				ScannedProfile: pluginv1.AccountProfile_builder{DisplayName: proto.String("Alice")}.Build(),
			}.Build(),
		}.Build(), nil
	}
	return pluginv1.PollAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
			Result: pluginv1.AccountCredentialResult_builder{
				CredentialJson: proto.String(`{"cookie":"MUSIC_U=secret_token"}`),
				Profile:        pluginv1.AccountProfile_builder{AccountId: proto.String("123"), DisplayName: proto.String("Alice"), Tier: proto.String("VIP")}.Build(),
				Renewable:      proto.Bool(true),
				ExpiresAt:      timestamppb.New(time.Now().Add(time.Hour)),
			}.Build(),
		}.Build(),
	}.Build(), nil
}

func (f *fakeAccountLinkPlugin) AnswerAccountLogin(context.Context, *pluginv1.AnswerAccountLoginRequest) (*pluginv1.AnswerAccountLoginResponse, error) {
	return pluginv1.AnswerAccountLoginResponse_builder{
		Step: pluginv1.AccountLoginStep_builder{
			Status: pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED.Enum(),
			Result: pluginv1.AccountCredentialResult_builder{
				CredentialJson: proto.String(`{"cookie":"MUSIC_U=manual_cookie"}`),
				Profile:        pluginv1.AccountProfile_builder{DisplayName: proto.String("ManualUser")}.Build(),
			}.Build(),
		}.Build(),
	}.Build(), nil
}

func (f *fakeAccountLinkPlugin) VerifyAccount(context.Context, *pluginv1.VerifyAccountRequest) (*pluginv1.VerifyAccountResponse, error) {
	return pluginv1.VerifyAccountResponse_builder{
		Status:  pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED.Enum(),
		Profile: pluginv1.AccountProfile_builder{DisplayName: proto.String("Alice Verified"), Tier: proto.String("SVIP")}.Build(),
		Diagnostics: []*pluginv1.AccountDiagnostic{
			pluginv1.AccountDiagnostic_builder{Key: proto.String("auth"), Label: proto.String("Auth"), Value: proto.String("OK"), Ok: proto.Bool(true)}.Build(),
		},
	}.Build(), nil
}

func (f *fakeAccountLinkPlugin) RefreshAccount(context.Context, *pluginv1.RefreshAccountRequest) (*pluginv1.RefreshAccountResponse, error) {
	return pluginv1.RefreshAccountResponse_builder{
		CredentialJson: proto.String(`{"cookie":"MUSIC_U=refreshed_token"}`),
		Profile:        pluginv1.AccountProfile_builder{DisplayName: proto.String("Alice"), Tier: proto.String("SVIP")}.Build(),
		ExpiresAt:      timestamppb.New(time.Now().Add(7 * 24 * time.Hour)),
	}.Build(), nil
}

func TestAccountLinkService(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, "sqlite:"+filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	fake := &fakeAccountLinkPlugin{}
	ps := connect.NewServer()
	pluginv1connect.RegisterAccountLinkServiceHandler(ps, fake)
	mux := http.NewServeMux()
	connecthttp.Mount(mux, ps)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	pluginClient := pluginv1connect.NewAccountLinkServiceClient(connect.NewClient(connecthttp.NewTransport(srv.Client(), srv.URL)))
	key := identity.Generate()
	svc := &rpc.AccountLinkService{
		Store:  db,
		Sealer: auth.NewCredentialSealer(key.Derive(auth.PluginAccountKeyPurpose)),
		Plugins: func() []rpc.AccountLinkPlugin {
			return []rpc.AccountLinkPlugin{{ID: "dev.mavio.music-netease", Name: "NetEase", Client: pluginClient}}
		},
	}

	adminUser := core.User{ID: core.NewID(), Name: "admin", Kind: core.UserAdmin}
	memberUser := core.User{ID: core.NewID(), Name: "bob", Kind: core.UserMember}
	adminCtx := auth.WithPrincipal(ctx, auth.Principal{User: adminUser})
	memberCtx := auth.WithPrincipal(ctx, auth.Principal{User: memberUser})

	// Member cannot link shared account.
	if _, err := svc.StartLinkedAccountLogin(memberCtx, userv1.StartLinkedAccountLoginRequest_builder{
		PluginId: proto.String("dev.mavio.music-netease"),
		Provider: proto.String("netease"),
		Method:   proto.String("qr"),
		Shared:   proto.Bool(true),
	}.Build()); connect.CodeOf(err) != connect.CodePermissionDenied {
		t.Fatalf("member shared login error = %v, want CodePermissionDenied", err)
	}

	// Admin links shared account via polling QR flow.
	startResp, err := svc.StartLinkedAccountLogin(adminCtx, userv1.StartLinkedAccountLoginRequest_builder{
		PluginId: proto.String("dev.mavio.music-netease"),
		Provider: proto.String("netease"),
		Method:   proto.String("qr"),
		Shared:   proto.Bool(true),
	}.Build())
	if err != nil {
		t.Fatalf("StartLinkedAccountLogin: %v", err)
	}
	if startResp.GetState().GetQr().GetContent() == "" {
		t.Fatalf("expected QR content in initial state")
	}

	// Wait for polling to reach SUCCEEDED.
	deadline := time.Now().Add(6 * time.Second)
	for time.Now().Before(deadline) {
		getResp, err := svc.GetLinkedAccountLogin(adminCtx, userv1.GetLinkedAccountLoginRequest_builder{
			LoginId: proto.String(startResp.GetLoginId()),
		}.Build())
		if err != nil {
			t.Fatal(err)
		}
		if getResp.GetState().GetStatus() == pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}

	// Member lists accounts and sees shared fallback active.
	listResp, err := svc.ListLinkedAccounts(memberCtx, userv1.ListLinkedAccountsRequest_builder{Category: proto.String("music")}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if len(listResp.GetAccounts()) != 1 || !listResp.GetAccounts()[0].GetUsingSharedFallback() {
		t.Fatalf("expected member to use shared fallback, got %+v", listResp.GetAccounts())
	}

	// ResolveCredentials for member returns shared credential.
	_, creds := svc.ResolveCredentials(memberCtx, "dev.mavio.music-netease")
	if string(creds["netease"]) != `{"cookie":"MUSIC_U=secret_token"}` {
		t.Fatalf("member resolved creds = %s, want shared secret_token", string(creds["netease"]))
	}

	// Member links their own personal account via AnswerLinkedAccountLogin.
	memberStart, err := svc.StartLinkedAccountLogin(memberCtx, userv1.StartLinkedAccountLoginRequest_builder{
		PluginId: proto.String("dev.mavio.music-netease"),
		Provider: proto.String("netease"),
		Method:   proto.String("cookie"),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AnswerLinkedAccountLogin(memberCtx, userv1.AnswerLinkedAccountLoginRequest_builder{
		LoginId:  proto.String(memberStart.GetLoginId()),
		PromptId: proto.String("cookie"),
		Value:    proto.String("MUSIC_U=manual_cookie"),
	}.Build()); err != nil {
		t.Fatal(err)
	}

	// Now member's personal credential overrides shared fallback.
	uid, creds := svc.ResolveCredentials(memberCtx, "dev.mavio.music-netease")
	if uid != memberUser.ID.String() || string(creds["netease"]) != `{"cookie":"MUSIC_U=manual_cookie"}` {
		t.Fatalf("personal override got uid=%q creds=%s", uid, string(creds["netease"]))
	}

	// VerifyLinkedAccount returns updated profile and diagnostics.
	verResp, err := svc.VerifyLinkedAccount(adminCtx, userv1.VerifyLinkedAccountRequest_builder{
		PluginId: proto.String("dev.mavio.music-netease"),
		Provider: proto.String("netease"),
		Shared:   proto.Bool(true),
	}.Build())
	if err != nil {
		t.Fatal(err)
	}
	if verResp.GetAccount().GetSharedProfile().GetDisplayName() != "Alice Verified" || len(verResp.GetAccount().GetDiagnostics()) != 1 {
		t.Fatalf("unexpected verify response: %+v", verResp.GetAccount())
	}

	// RefreshExpiring refreshes the shared credential.
	svc.RefreshExpiring(ctx)
	_, refreshed := svc.ResolveCredentials(adminCtx, "dev.mavio.music-netease")
	if string(refreshed["netease"]) != `{"cookie":"MUSIC_U=refreshed_token"}` {
		t.Fatalf("refreshed creds = %s, want refreshed_token", string(refreshed["netease"]))
	}
}
