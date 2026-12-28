package rpc

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"connectrpc.com/connect/v2"
	"golang.org/x/text/language"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/mavioai/mavio/apps/server/internal/activity"
	"github.com/mavioai/mavio/apps/server/internal/auth"
	"github.com/mavioai/mavio/libs/core"
	"github.com/mavioai/mavio/libs/plugin/manifest"
	pluginv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/plugin/v1/pluginv1connect"
	userv1 "github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1"
	"github.com/mavioai/mavio/libs/proto/gen/go/mavio/user/v1/userv1connect"
)

// AccountLinkPlugin is a running plugin implementing CAPABILITY_ACCOUNT_LINK.
type AccountLinkPlugin struct {
	ID     string
	Name   string
	Client pluginv1connect.AccountLinkServiceClient
}

// AccountLinkService implements userv1connect.AccountLinkServiceHandler,
// manages encrypted external account credentials in Store, runs login polling
// sessions for clients and resolves effective credentials per user for plugins.
type AccountLinkService struct {
	Store         core.Store
	Sealer        *auth.CredentialSealer
	Plugins       func() []AccountLinkPlugin
	PluginLocales func(id string) manifest.Locales
	Activity      *activity.Log
	Logger        *slog.Logger

	mu       sync.Mutex
	sessions map[string]*accountLoginSession
}

var _ userv1connect.AccountLinkServiceHandler = (*AccountLinkService)(nil)

const (
	accountLoginMaxAge      = 10 * time.Minute
	accountLoginPollMax     = 5 * time.Minute
	accountLoginMinInterval = 300 * time.Millisecond
	accountLoginMaxInterval = 15 * time.Second
	accountCallTimeout      = 15 * time.Second
	accountPollTimeout      = 35 * time.Second
)

type accountLoginSession struct {
	id          string
	ownerID     core.ID
	pluginID    string
	provider    string
	method      string
	shared      bool
	wanted      []language.Tag
	createdAt   time.Time
	client      pluginv1connect.AccountLinkServiceClient
	pluginState string

	mu          sync.Mutex
	state       *userv1.LinkedAccountLoginState
	done        bool
	cancelPoll  context.CancelFunc
	subscribers map[chan *userv1.LinkedAccountLoginState]struct{}
}

func accountAAD(pluginID, provider, scope string) string {
	return pluginID + "\x00" + provider + "\x00" + scope
}

func (s *AccountLinkService) log() *slog.Logger {
	if s.Logger != nil {
		return s.Logger
	}
	return slog.Default()
}

func (s *AccountLinkService) findPlugin(id string) (AccountLinkPlugin, error) {
	if s.Plugins != nil {
		for _, p := range s.Plugins() {
			if p.ID == id && p.Client != nil {
				return p, nil
			}
		}
	}
	return AccountLinkPlugin{}, connect.Errorf(connect.CodeFailedPrecondition, "account linking plugin %s is not running", id)
}

// ResolveCredentials resolves the calling user's effective decrypted
// credentials (personal > enabled shared fallback) for pluginID.
func (s *AccountLinkService) ResolveCredentials(ctx context.Context, pluginID string) (string, map[string]json.RawMessage) {
	if s == nil || s.Store == nil || s.Sealer == nil || pluginID == "" {
		return "", nil
	}
	var userID string
	scopes := []string{core.SharedAccountScope}
	if p, ok := auth.FromContext(ctx); ok && !p.User.ID.IsZero() {
		userID = p.User.ID.String()
		scopes = append(scopes, userID)
	}
	rows, err := s.Store.PluginAccounts().ListByPlugin(ctx, pluginID, scopes...)
	if err != nil || len(rows) == 0 {
		return userID, nil
	}
	byProviderPersonal := map[string]core.PluginAccountCredential{}
	byProviderShared := map[string]core.PluginAccountCredential{}
	for _, r := range rows {
		if r.Scope == core.SharedAccountScope {
			byProviderShared[r.Provider] = r
		} else {
			byProviderPersonal[r.Provider] = r
		}
	}
	providers := map[string]struct{}{}
	for p := range byProviderPersonal {
		providers[p] = struct{}{}
	}
	for p := range byProviderShared {
		providers[p] = struct{}{}
	}
	out := map[string]json.RawMessage{}
	resolvedUserID := ""
	for prov := range providers {
		if r, ok := byProviderPersonal[prov]; ok && r.SealedCredential != "" && r.Status != core.PluginAccountExpired && r.Status != core.PluginAccountDisconnected {
			if raw, err := s.Sealer.Open(accountAAD(pluginID, prov, r.Scope), r.SealedCredential); err == nil && json.Valid([]byte(raw)) {
				out[prov] = json.RawMessage(raw)
				resolvedUserID = userID
				continue
			}
		}
		if r, ok := byProviderShared[prov]; ok && r.AllowSharedFallback && r.SealedCredential != "" && r.Status != core.PluginAccountExpired && r.Status != core.PluginAccountDisconnected {
			if raw, err := s.Sealer.Open(accountAAD(pluginID, prov, r.Scope), r.SealedCredential); err == nil && json.Valid([]byte(raw)) {
				out[prov] = json.RawMessage(raw)
			}
		}
	}
	if len(out) == 0 {
		return userID, nil
	}
	return resolvedUserID, out
}

// RefreshExpiring refreshes renewable credentials nearing expiry.
func (s *AccountLinkService) RefreshExpiring(ctx context.Context) {
	if s == nil || s.Store == nil || s.Sealer == nil || s.Plugins == nil {
		return
	}
	due, err := s.Store.PluginAccounts().ListRenewable(ctx, time.Now().Add(24*time.Hour))
	if err != nil || len(due) == 0 {
		return
	}
	byID := map[string]AccountLinkPlugin{}
	for _, p := range s.Plugins() {
		byID[p.ID] = p
	}
	for _, row := range due {
		p, ok := byID[row.PluginID]
		if !ok || p.Client == nil {
			continue
		}
		plain, err := s.Sealer.Open(accountAAD(row.PluginID, row.Provider, row.Scope), row.SealedCredential)
		if err != nil {
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, accountCallTimeout)
		resp, err := p.Client.RefreshAccount(callCtx, pluginv1.RefreshAccountRequest_builder{
			Provider:       proto.String(row.Provider),
			CredentialJson: proto.String(plain),
		}.Build())
		cancel()
		now := time.Now()
		row.CheckedAt = &now
		if err != nil {
			s.log().WarnContext(ctx, "refresh linked account failed", "plugin", row.PluginID, "provider", row.Provider, "scope", row.Scope, "err", err)
			if connect.CodeOf(err) == connect.CodeUnauthenticated {
				row.Status = core.PluginAccountExpired
				row.StatusMessage = err.Error()
				_ = s.Store.PluginAccounts().Put(ctx, &row)
			}
			continue
		}
		if credJSON := resp.GetCredentialJson(); credJSON != "" {
			sealed, err := s.Sealer.Seal(accountAAD(row.PluginID, row.Provider, row.Scope), credJSON)
			if err != nil {
				continue
			}
			row.SealedCredential = sealed
		}
		if resp.GetProfile() != nil {
			if raw, err := protojson.Marshal(resp.GetProfile()); err == nil {
				row.ProfileJSON = string(raw)
			}
		}
		if resp.GetExpiresAt() != nil {
			t := resp.GetExpiresAt().AsTime()
			row.ExpiresAt = &t
		}
		row.Status = core.PluginAccountConnected
		row.StatusMessage = ""
		if err := s.Store.PluginAccounts().Put(ctx, &row); err != nil {
			s.log().WarnContext(ctx, "save refreshed linked account failed", "plugin", row.PluginID, "provider", row.Provider, "err", err)
		}
	}
}

// ListLinkedAccounts lists all linkable providers and the calling user's status.
func (s *AccountLinkService) ListLinkedAccounts(ctx context.Context, req *userv1.ListLinkedAccountsRequest) (*userv1.ListLinkedAccountsResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	var plugs []AccountLinkPlugin
	if s.Plugins != nil {
		plugs = s.Plugins()
	}
	rows, err := s.Store.PluginAccounts().ListForScopes(ctx, p.User.ID.String(), core.SharedAccountScope)
	if err != nil {
		return nil, connectError(ctx, err)
	}
	personalMap := map[string]core.PluginAccountCredential{}
	sharedMap := map[string]core.PluginAccountCredential{}
	for _, r := range rows {
		k := r.PluginID + "\x00" + r.Provider
		if r.Scope == core.SharedAccountScope {
			sharedMap[k] = r
		} else {
			personalMap[k] = r
		}
	}
	wantCategory := strings.ToLower(strings.TrimSpace(req.GetCategory()))
	wanted := wantedLanguages(ctx)
	var out []*userv1.LinkedAccount
	for _, pl := range plugs {
		if pl.Client == nil {
			continue
		}
		callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		resp, err := pl.Client.ListAccountProviders(callCtx, &pluginv1.ListAccountProvidersRequest{})
		cancel()
		if err != nil {
			s.log().WarnContext(ctx, "list account providers failed", "plugin", pl.ID, "err", err)
			continue
		}
		tr := s.translatorFor(wanted, pl.ID)
		for _, info := range resp.GetProviders() {
			if wantCategory != "" && strings.ToLower(info.GetCategory()) != wantCategory {
				continue
			}
			k := pl.ID + "\x00" + info.GetId()
			pers, hasPers := personalMap[k]
			sh, hasSh := sharedMap[k]
			out = append(out, buildLinkedAccount(pl, info, pers, hasPers, sh, hasSh, p.User.IsAdmin(), nil, tr))
		}
	}
	slices.SortFunc(out, func(a, b *userv1.LinkedAccount) int {
		// Show streaming platforms (supports_shared) before personal scrobblers.
		if a.GetProvider().GetSupportsShared() != b.GetProvider().GetSupportsShared() {
			if a.GetProvider().GetSupportsShared() {
				return -1
			}
			return 1
		}
		if a.GetPluginId() != b.GetPluginId() {
			return strings.Compare(a.GetPluginId(), b.GetPluginId())
		}
		return strings.Compare(a.GetProvider().GetId(), b.GetProvider().GetId())
	})
	return userv1.ListLinkedAccountsResponse_builder{Accounts: out}.Build(), nil
}

// StartLinkedAccountLogin starts a login flow and optional background polling.
func (s *AccountLinkService) StartLinkedAccountLogin(ctx context.Context, req *userv1.StartLinkedAccountLoginRequest) (*userv1.StartLinkedAccountLoginResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetShared() && !p.User.IsAdmin() {
		return nil, connect.NewError(connect.CodePermissionDenied, "only administrators can link a shared family account")
	}
	pl, err := s.findPlugin(req.GetPluginId())
	if err != nil {
		return nil, err
	}
	if req.GetShared() {
		listResp, err := pl.Client.ListAccountProviders(ctx, &pluginv1.ListAccountProvidersRequest{})
		if err != nil {
			return nil, connectError(ctx, err)
		}
		supported := false
		for _, pr := range listResp.GetProviders() {
			if pr.GetId() == req.GetProvider() && pr.GetSupportsShared() {
				supported = true
				break
			}
		}
		if !supported {
			return nil, connect.Errorf(connect.CodeFailedPrecondition, "provider %s does not support shared family accounts", req.GetProvider())
		}
	}
	callCtx, cancel := context.WithTimeout(ctx, accountCallTimeout)
	defer cancel()
	resp, err := pl.Client.StartAccountLogin(callCtx, pluginv1.StartAccountLoginRequest_builder{
		Provider: proto.String(req.GetProvider()),
		Method:   proto.String(req.GetMethod()),
	}.Build())
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || connect.CodeOf(err) == connect.CodeDeadlineExceeded || strings.Contains(err.Error(), "deadline exceeded") {
			msg := "The service did not respond in time. Check your network or plugin proxy settings and try again."
			if matchLocale(wantedLanguages(ctx)) == "zh-Hans" {
				msg = "服务响应超时，请检查网络连接或插件代理设置后重试。"
			}
			return nil, connect.NewError(connect.CodeUnavailable, msg)
		}
		return nil, connectError(ctx, err)
	}
	step := resp.GetStep()
	if step == nil {
		return nil, connect.NewError(connect.CodeInternal, "plugin returned empty login step")
	}
	loginID := core.NewID().String()
	sess := &accountLoginSession{
		id:          loginID,
		ownerID:     p.User.ID,
		pluginID:    pl.ID,
		provider:    req.GetProvider(),
		method:      req.GetMethod(),
		shared:      req.GetShared(),
		wanted:      wantedLanguages(ctx),
		createdAt:   time.Now(),
		client:      pl.Client,
		subscribers: map[chan *userv1.LinkedAccountLoginState]struct{}{},
	}
	state, err := s.applyStep(ctx, sess, step)
	if err != nil {
		return nil, err
	}
	s.registerSession(sess)
	if !isTerminalStep(step.GetStatus()) && step.GetPollAfterMs() > 0 {
		s.startPolling(sess, clampPollInterval(step.GetPollAfterMs()))
	}
	return userv1.StartLinkedAccountLoginResponse_builder{
		LoginId: &loginID,
		State:   state,
	}.Build(), nil
}

// GetLinkedAccountLogin returns the current sanitized snapshot of a login.
func (s *AccountLinkService) GetLinkedAccountLogin(ctx context.Context, req *userv1.GetLinkedAccountLoginRequest) (*userv1.GetLinkedAccountLoginResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	sess, err := s.getSession(req.GetLoginId(), p.User.ID)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	st := proto.Clone(sess.state).(*userv1.LinkedAccountLoginState)
	sess.mu.Unlock()
	return userv1.GetLinkedAccountLoginResponse_builder{State: st}.Build(), nil
}

// WatchLinkedAccountLogin streams sanitized login updates until completion.
func (s *AccountLinkService) WatchLinkedAccountLogin(ctx context.Context, req *userv1.WatchLinkedAccountLoginRequest, stream userv1connect.AccountLinkServiceWatchLinkedAccountLoginServerStream) error {
	p, err := principal(ctx)
	if err != nil {
		return err
	}
	sess, err := s.getSession(req.GetLoginId(), p.User.ID)
	if err != nil {
		return err
	}
	ch := make(chan *userv1.LinkedAccountLoginState, 8)
	sess.mu.Lock()
	initial := proto.Clone(sess.state).(*userv1.LinkedAccountLoginState)
	done := sess.done
	if !done {
		sess.subscribers[ch] = struct{}{}
	}
	sess.mu.Unlock()

	defer func() {
		sess.mu.Lock()
		delete(sess.subscribers, ch)
		sess.mu.Unlock()
	}()

	if err := stream.Send(userv1.WatchLinkedAccountLoginResponse_builder{State: initial}.Build()); err != nil {
		return err
	}
	if done {
		return nil
	}
	for {
		select {
		case <-ctx.Done():
			return nil
		case st, ok := <-ch:
			if !ok {
				return nil
			}
			if err := stream.Send(userv1.WatchLinkedAccountLoginResponse_builder{State: st}.Build()); err != nil {
				return err
			}
			if isTerminalStep(st.GetStatus()) {
				return nil
			}
		}
	}
}

// AnswerLinkedAccountLogin submits the user's answer to a login prompt.
func (s *AccountLinkService) AnswerLinkedAccountLogin(ctx context.Context, req *userv1.AnswerLinkedAccountLoginRequest) (*userv1.AnswerLinkedAccountLoginResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	sess, err := s.getSession(req.GetLoginId(), p.User.ID)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	if sess.done {
		sess.mu.Unlock()
		return nil, connect.NewError(connect.CodeFailedPrecondition, "login session has already ended")
	}
	pluginState := sess.pluginState
	sess.mu.Unlock()

	callCtx, cancel := context.WithTimeout(ctx, accountCallTimeout)
	defer cancel()
	resp, err := sess.client.AnswerAccountLogin(callCtx, pluginv1.AnswerAccountLoginRequest_builder{
		Provider: proto.String(sess.provider),
		Method:   proto.String(sess.method),
		State:    proto.String(pluginState),
		PromptId: proto.String(req.GetPromptId()),
		Value:    proto.String(req.GetValue()),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}
	step := resp.GetStep()
	if step == nil {
		return nil, connect.NewError(connect.CodeInternal, "plugin returned empty login step")
	}
	st, err := s.applyStep(ctx, sess, step)
	if err != nil {
		return nil, err
	}
	if !isTerminalStep(step.GetStatus()) && step.GetPollAfterMs() > 0 {
		s.startPolling(sess, clampPollInterval(step.GetPollAfterMs()))
	}
	return userv1.AnswerLinkedAccountLoginResponse_builder{State: st}.Build(), nil
}

// CancelLinkedAccountLogin stops polling and cancels an active login session.
func (s *AccountLinkService) CancelLinkedAccountLogin(ctx context.Context, req *userv1.CancelLinkedAccountLoginRequest) (*userv1.CancelLinkedAccountLoginResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	sess, err := s.getSession(req.GetLoginId(), p.User.ID)
	if err != nil {
		return nil, err
	}
	sess.mu.Lock()
	if sess.cancelPoll != nil {
		sess.cancelPoll()
		sess.cancelPoll = nil
	}
	if !sess.done {
		sess.done = true
		sess.state.SetStatus(pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED)
		sess.state.SetError("canceled")
		sess.broadcastLocked()
	}
	sess.mu.Unlock()
	return &userv1.CancelLinkedAccountLoginResponse{}, nil
}

// DisconnectLinkedAccount removes a linked credential.
func (s *AccountLinkService) DisconnectLinkedAccount(ctx context.Context, req *userv1.DisconnectLinkedAccountRequest) (*userv1.DisconnectLinkedAccountResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	scope := p.User.ID.String()
	if req.GetShared() {
		if !p.User.IsAdmin() {
			return nil, connect.NewError(connect.CodePermissionDenied, "only administrators can disconnect a shared family account")
		}
		scope = core.SharedAccountScope
		if existing, err := s.Store.PluginAccounts().Get(ctx, req.GetPluginId(), req.GetProvider(), scope); err == nil && existing.AllowSharedFallback {
			existing.SealedCredential = ""
			existing.ProfileJSON = ""
			existing.Status = core.PluginAccountDisconnected
			existing.StatusMessage = ""
			existing.Renewable = false
			existing.ExpiresAt = nil
			existing.CheckedAt = nil
			if err := s.Store.PluginAccounts().Put(ctx, &existing); err != nil {
				return nil, connectError(ctx, err)
			}
			return &userv1.DisconnectLinkedAccountResponse{}, nil
		}
	}
	if err := s.Store.PluginAccounts().Delete(ctx, req.GetPluginId(), req.GetProvider(), scope); err != nil {
		return nil, connectError(ctx, err)
	}
	return &userv1.DisconnectLinkedAccountResponse{}, nil
}

// VerifyLinkedAccount validates the stored credential and fetches diagnostics.
func (s *AccountLinkService) VerifyLinkedAccount(ctx context.Context, req *userv1.VerifyLinkedAccountRequest) (*userv1.VerifyLinkedAccountResponse, error) {
	p, err := principal(ctx)
	if err != nil {
		return nil, err
	}
	if req.GetShared() && !p.User.IsAdmin() {
		return nil, connect.NewError(connect.CodePermissionDenied, "only administrators can verify the shared family account")
	}
	pl, err := s.findPlugin(req.GetPluginId())
	if err != nil {
		return nil, err
	}
	scope := p.User.ID.String()
	if req.GetShared() {
		scope = core.SharedAccountScope
	}
	var credPlain string
	row, rowErr := s.Store.PluginAccounts().Get(ctx, pl.ID, req.GetProvider(), scope)
	hasRow := rowErr == nil
	if rowErr != nil && !errors.Is(rowErr, core.ErrNotFound) {
		return nil, connectError(ctx, rowErr)
	}
	if hasRow && row.SealedCredential != "" {
		credPlain, err = s.Sealer.Open(accountAAD(pl.ID, req.GetProvider(), scope), row.SealedCredential)
		if err != nil {
			row.Status = core.PluginAccountError
			row.StatusMessage = "stored credential could not be decrypted; please sign in again"
			_ = s.Store.PluginAccounts().Put(ctx, &row)
			return nil, connect.NewError(connect.CodeFailedPrecondition, row.StatusMessage)
		}
	}

	callCtx, cancel := context.WithTimeout(ctx, accountCallTimeout)
	defer cancel()
	vResp, err := pl.Client.VerifyAccount(callCtx, pluginv1.VerifyAccountRequest_builder{
		Provider:       proto.String(req.GetProvider()),
		CredentialJson: proto.String(credPlain),
	}.Build())
	if err != nil {
		return nil, connectError(ctx, err)
	}

	now := time.Now()
	if hasRow && row.SealedCredential != "" {
		row.Status = protoStatusToCore(vResp.GetStatus())
		row.StatusMessage = vResp.GetMessage()
		row.CheckedAt = &now
		if vResp.GetProfile() != nil {
			if raw, err := protojson.Marshal(vResp.GetProfile()); err == nil {
				row.ProfileJSON = string(raw)
			}
		}
		if vResp.GetExpiresAt() != nil {
			t := vResp.GetExpiresAt().AsTime()
			row.ExpiresAt = &t
		}
		if refreshed := vResp.GetRefreshedCredentialJson(); refreshed != "" {
			if sealed, err := s.Sealer.Seal(accountAAD(pl.ID, req.GetProvider(), scope), refreshed); err == nil {
				row.SealedCredential = sealed
			}
		}
		if err := s.Store.PluginAccounts().Put(ctx, &row); err != nil {
			return nil, connectError(ctx, err)
		}
	}

	acct, err := s.buildSingleAccount(ctx, pl, req.GetProvider(), p, vResp.GetDiagnostics())
	if err != nil {
		return nil, err
	}
	return userv1.VerifyLinkedAccountResponse_builder{Account: acct}.Build(), nil
}

// SetSharedAccountFallback enables or disables family shared fallback for a provider.
func (s *AccountLinkService) SetSharedAccountFallback(ctx context.Context, req *userv1.SetSharedAccountFallbackRequest) (*userv1.SetSharedAccountFallbackResponse, error) {
	p, err := admin(ctx)
	if err != nil {
		return nil, err
	}
	pl, err := s.findPlugin(req.GetPluginId())
	if err != nil {
		return nil, err
	}
	row, err := s.Store.PluginAccounts().Get(ctx, pl.ID, req.GetProvider(), core.SharedAccountScope)
	switch {
	case errors.Is(err, core.ErrNotFound):
		row = core.PluginAccountCredential{
			PluginID:            pl.ID,
			Provider:            req.GetProvider(),
			Scope:               core.SharedAccountScope,
			Status:              core.PluginAccountDisconnected,
			AllowSharedFallback: req.GetAllowSharedFallback(),
		}
	case err != nil:
		return nil, connectError(ctx, err)
	default:
		row.AllowSharedFallback = req.GetAllowSharedFallback()
	}
	if err := s.Store.PluginAccounts().Put(ctx, &row); err != nil {
		return nil, connectError(ctx, err)
	}
	acct, err := s.buildSingleAccount(ctx, pl, req.GetProvider(), p, nil)
	if err != nil {
		return nil, err
	}
	return userv1.SetSharedAccountFallbackResponse_builder{Account: acct}.Build(), nil
}

func (s *AccountLinkService) buildSingleAccount(ctx context.Context, pl AccountLinkPlugin, providerID string, p auth.Principal, diagnostics []*pluginv1.AccountDiagnostic) (*userv1.LinkedAccount, error) {
	listResp, err := pl.Client.ListAccountProviders(ctx, &pluginv1.ListAccountProvidersRequest{})
	if err != nil {
		return nil, connectError(ctx, err)
	}
	var info *pluginv1.AccountProviderInfo
	for _, pr := range listResp.GetProviders() {
		if pr.GetId() == providerID {
			info = pr
			break
		}
	}
	if info == nil {
		return nil, connect.Errorf(connect.CodeNotFound, "provider %s not found on plugin %s", providerID, pl.ID)
	}
	pers, persErr := s.Store.PluginAccounts().Get(ctx, pl.ID, providerID, p.User.ID.String())
	sh, shErr := s.Store.PluginAccounts().Get(ctx, pl.ID, providerID, core.SharedAccountScope)
	tr := s.translatorFor(wantedLanguages(ctx), pl.ID)
	return buildLinkedAccount(pl, info, pers, persErr == nil, sh, shErr == nil, p.User.IsAdmin(), diagnostics, tr), nil
}

func (s *AccountLinkService) applyStep(ctx context.Context, sess *accountLoginSession, step *pluginv1.AccountLoginStep) (*userv1.LinkedAccountLoginState, error) {
	var connectedProfile *pluginv1.AccountProfile
	if step.GetStatus() == pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED {
		res := step.GetResult()
		if res == nil || res.GetCredentialJson() == "" {
			return nil, connect.NewError(connect.CodeInternal, "plugin succeeded login without credential")
		}
		scope := sess.ownerID.String()
		userID := sess.ownerID
		allowShared := false
		if sess.shared {
			scope = core.SharedAccountScope
			userID = core.ID{}
			// Default family shared accounts to fallback enabled unless explicitly turned off before.
			allowShared = true
			if existing, err := s.Store.PluginAccounts().Get(ctx, sess.pluginID, sess.provider, scope); err == nil {
				allowShared = existing.AllowSharedFallback || existing.SealedCredential == ""
			}
		}
		sealed, err := s.Sealer.Seal(accountAAD(sess.pluginID, sess.provider, scope), res.GetCredentialJson())
		if err != nil {
			return nil, connectError(ctx, err)
		}
		var profileJSON string
		if res.GetProfile() != nil {
			connectedProfile = res.GetProfile()
			if raw, err := protojson.Marshal(res.GetProfile()); err == nil {
				profileJSON = string(raw)
			}
		}
		now := time.Now()
		var exp *time.Time
		if res.GetExpiresAt() != nil {
			t := res.GetExpiresAt().AsTime()
			exp = &t
		}
		cred := &core.PluginAccountCredential{
			PluginID:            sess.pluginID,
			Provider:            sess.provider,
			Scope:               scope,
			UserID:              userID,
			SealedCredential:    sealed,
			ProfileJSON:         profileJSON,
			Status:              core.PluginAccountConnected,
			AllowSharedFallback: allowShared,
			Renewable:           res.GetRenewable(),
			ExpiresAt:           exp,
			CheckedAt:           &now,
		}
		if err := s.Store.PluginAccounts().Put(ctx, cred); err != nil {
			return nil, connectError(ctx, err)
		}
	}

	// Preserve QR / DeviceCode / URL payloads across poll updates that omit them
	// (e.g. QQ ptqrshow PNG bytes or YouTube device code while polling).
	sess.mu.Lock()
	prev := sess.state
	sess.mu.Unlock()

	qr := step.GetQr()
	deviceCode := step.GetDeviceCode()
	loginURL := step.GetUrl()
	if prev != nil && step.GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED &&
		step.GetStatus() != pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_PROMPT {
		if qr == nil {
			qr = prev.GetQr()
		}
		if deviceCode == nil {
			deviceCode = prev.GetDeviceCode()
		}
		if loginURL == nil {
			loginURL = prev.GetUrl()
		}
	}

	tr := s.translatorFor(sess.wanted, sess.pluginID)
	sanitized := localizeLoginState(userv1.LinkedAccountLoginState_builder{
		LoginId:          proto.String(sess.id),
		PluginId:         proto.String(sess.pluginID),
		Provider:         proto.String(sess.provider),
		Method:           proto.String(sess.method),
		Shared:           proto.Bool(sess.shared),
		Status:           step.GetStatus().Enum(),
		Qr:               qr,
		DeviceCode:       deviceCode,
		Url:              loginURL,
		Prompt:           step.GetPrompt(),
		ScannedProfile:   step.GetScannedProfile(),
		ConnectedProfile: connectedProfile,
		Message:          proto.String(step.GetMessage()),
		Error:            proto.String(step.GetError()),
	}.Build(), tr)

	sess.mu.Lock()
	if step.GetState() != "" {
		sess.pluginState = step.GetState()
	}
	sess.state = sanitized
	if isTerminalStep(step.GetStatus()) {
		sess.done = true
		if sess.cancelPoll != nil {
			sess.cancelPoll()
			sess.cancelPoll = nil
		}
	}
	sess.broadcastLocked()
	clone := proto.Clone(sanitized).(*userv1.LinkedAccountLoginState)
	sess.mu.Unlock()
	return clone, nil
}

func (sess *accountLoginSession) broadcastLocked() {
	for ch := range sess.subscribers {
		st := proto.Clone(sess.state).(*userv1.LinkedAccountLoginState)
		select {
		case ch <- st:
		default:
			// Drop oldest unread snapshot so slow watchers see latest state.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- st:
			default:
			}
		}
		if sess.done {
			close(ch)
			delete(sess.subscribers, ch)
		}
	}
}

func (s *AccountLinkService) startPolling(sess *accountLoginSession, interval time.Duration) {
	sess.mu.Lock()
	if sess.done {
		sess.mu.Unlock()
		return
	}
	if sess.cancelPoll != nil {
		sess.cancelPoll()
	}
	pollCtx, cancel := context.WithTimeout(context.Background(), accountLoginPollMax)
	sess.cancelPoll = cancel
	sess.mu.Unlock()

	go func() {
		defer cancel()
		wait := interval
		for {
			timer := time.NewTimer(wait)
			select {
			case <-pollCtx.Done():
				timer.Stop()
				return
			case <-timer.C:
			}
			sess.mu.Lock()
			if sess.done {
				sess.mu.Unlock()
				return
			}
			pluginState := sess.pluginState
			sess.mu.Unlock()

			callCtx, callCancel := context.WithTimeout(pollCtx, accountPollTimeout)
			resp, err := sess.client.PollAccountLogin(callCtx, pluginv1.PollAccountLoginRequest_builder{
				Provider: proto.String(sess.provider),
				Method:   proto.String(sess.method),
				State:    proto.String(pluginState),
			}.Build())
			callCancel()
			if err != nil {
				if pollCtx.Err() != nil {
					return
				}
				sess.mu.Lock()
				if !sess.done {
					sess.done = true
					sess.state.SetStatus(pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED)
					sess.state.SetError(err.Error())
					sess.broadcastLocked()
				}
				sess.mu.Unlock()
				return
			}
			step := resp.GetStep()
			if step == nil {
				return
			}
			if _, err := s.applyStep(pollCtx, sess, step); err != nil {
				s.log().WarnContext(pollCtx, "apply polled login step failed", "plugin", sess.pluginID, "err", err)
				return
			}
			if isTerminalStep(step.GetStatus()) || step.GetPollAfterMs() <= 0 {
				return
			}
			wait = clampPollInterval(step.GetPollAfterMs())
		}
	}()
}

func (s *AccountLinkService) registerSession(sess *accountLoginSession) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sessions == nil {
		s.sessions = map[string]*accountLoginSession{}
	}
	cutoff := time.Now().Add(-accountLoginMaxAge)
	for id, old := range s.sessions {
		if old.createdAt.Before(cutoff) {
			old.mu.Lock()
			if old.cancelPoll != nil {
				old.cancelPoll()
			}
			old.mu.Unlock()
			delete(s.sessions, id)
		}
	}
	s.sessions[sess.id] = sess
}

func (s *AccountLinkService) getSession(loginID string, ownerID core.ID) (*accountLoginSession, error) {
	s.mu.Lock()
	sess := s.sessions[loginID]
	s.mu.Unlock()
	if sess == nil || sess.ownerID != ownerID {
		return nil, connect.Errorf(connect.CodeNotFound, "login session %s not found", loginID)
	}
	return sess, nil
}

func clampPollInterval(ms int32) time.Duration {
	d := time.Duration(ms) * time.Millisecond
	if d < accountLoginMinInterval {
		return accountLoginMinInterval
	}
	if d > accountLoginMaxInterval {
		return accountLoginMaxInterval
	}
	return d
}

func isTerminalStep(st pluginv1.AccountLoginStepStatus) bool {
	switch st {
	case pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_SUCCEEDED,
		pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_EXPIRED,
		pluginv1.AccountLoginStepStatus_ACCOUNT_LOGIN_STEP_STATUS_FAILED:
		return true
	default:
		return false
	}
}

func coreStatusToProto(s core.PluginAccountStatus) pluginv1.AccountStatus {
	switch s {
	case core.PluginAccountConnected:
		return pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED
	case core.PluginAccountExpiring:
		return pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRING
	case core.PluginAccountExpired:
		return pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRED
	case core.PluginAccountError:
		return pluginv1.AccountStatus_ACCOUNT_STATUS_ERROR
	default:
		return pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED
	}
}

func protoStatusToCore(s pluginv1.AccountStatus) core.PluginAccountStatus {
	switch s {
	case pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED:
		return core.PluginAccountConnected
	case pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRING:
		return core.PluginAccountExpiring
	case pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRED:
		return core.PluginAccountExpired
	case pluginv1.AccountStatus_ACCOUNT_STATUS_ERROR:
		return core.PluginAccountError
	default:
		return core.PluginAccountDisconnected
	}
}

func parseProfileJSON(raw string) *pluginv1.AccountProfile {
	if raw == "" {
		return nil
	}
	p := &pluginv1.AccountProfile{}
	if err := protojson.Unmarshal([]byte(raw), p); err != nil {
		return nil
	}
	return p
}

func (s *AccountLinkService) translatorFor(wanted []language.Tag, pluginID string) func(string) string {
	if s.PluginLocales != nil && len(wanted) > 0 {
		if l := s.PluginLocales(pluginID); len(l) > 0 {
			return l.Translator(wanted)
		}
	}
	return func(v string) string { return v }
}

func localizeAccountProviderInfo(info *pluginv1.AccountProviderInfo, tr func(string) string) *pluginv1.AccountProviderInfo {
	if info == nil {
		return nil
	}
	out := proto.Clone(info).(*pluginv1.AccountProviderInfo)
	if out.GetName() != "" {
		out.SetName(tr(out.GetName()))
	}
	if out.GetDescription() != "" {
		out.SetDescription(tr(out.GetDescription()))
	}
	for _, m := range out.GetMethods() {
		if m.GetName() != "" {
			m.SetName(tr(m.GetName()))
		}
		if m.GetDescription() != "" {
			m.SetDescription(tr(m.GetDescription()))
		}
	}
	return out
}

func localizeAccountProfile(prof *pluginv1.AccountProfile, tr func(string) string) *pluginv1.AccountProfile {
	if prof == nil {
		return nil
	}
	out := proto.Clone(prof).(*pluginv1.AccountProfile)
	if out.GetDisplayName() != "" {
		out.SetDisplayName(tr(out.GetDisplayName()))
	}
	if out.GetTier() != "" {
		out.SetTier(tr(out.GetTier()))
	}
	if out.GetSubtitle() != "" {
		out.SetSubtitle(tr(out.GetSubtitle()))
	}
	return out
}

func localizeAccountDiagnostics(diags []*pluginv1.AccountDiagnostic, tr func(string) string) []*pluginv1.AccountDiagnostic {
	if len(diags) == 0 {
		return nil
	}
	out := make([]*pluginv1.AccountDiagnostic, len(diags))
	for i, d := range diags {
		cp := proto.Clone(d).(*pluginv1.AccountDiagnostic)
		if cp.GetLabel() != "" {
			cp.SetLabel(tr(cp.GetLabel()))
		}
		if cp.GetValue() != "" {
			cp.SetValue(tr(cp.GetValue()))
		}
		out[i] = cp
	}
	return out
}

func localizeLoginState(st *userv1.LinkedAccountLoginState, tr func(string) string) *userv1.LinkedAccountLoginState {
	if st == nil {
		return nil
	}
	out := proto.Clone(st).(*userv1.LinkedAccountLoginState)
	if out.GetMessage() != "" {
		out.SetMessage(tr(out.GetMessage()))
	}
	if out.GetError() != "" {
		out.SetError(tr(out.GetError()))
	}
	if qr := out.GetQr(); qr != nil && qr.GetHint() != "" {
		qr.SetHint(tr(qr.GetHint()))
	}
	if u := out.GetUrl(); u != nil && u.GetInstructions() != "" {
		u.SetInstructions(tr(u.GetInstructions()))
	}
	if pr := out.GetPrompt(); pr != nil {
		if pr.GetMessage() != "" {
			pr.SetMessage(tr(pr.GetMessage()))
		}
		if pr.GetPlaceholder() != "" {
			pr.SetPlaceholder(tr(pr.GetPlaceholder()))
		}
		if pr.GetHelp() != "" {
			pr.SetHelp(tr(pr.GetHelp()))
		}
	}
	if out.GetScannedProfile() != nil {
		out.SetScannedProfile(localizeAccountProfile(out.GetScannedProfile(), tr))
	}
	if out.GetConnectedProfile() != nil {
		out.SetConnectedProfile(localizeAccountProfile(out.GetConnectedProfile(), tr))
	}
	return out
}

func buildLinkedAccount(
	pl AccountLinkPlugin,
	info *pluginv1.AccountProviderInfo,
	pers core.PluginAccountCredential, hasPers bool,
	sh core.PluginAccountCredential, hasSh bool,
	isAdmin bool,
	diagnostics []*pluginv1.AccountDiagnostic,
	tr func(string) string,
) *userv1.LinkedAccount {
	if tr == nil {
		tr = func(v string) string { return v }
	}
	persStatus := pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED
	var persProfile *pluginv1.AccountProfile
	var persExp, persChk *timestamppb.Timestamp
	var statusMsg string
	if hasPers && pers.SealedCredential != "" {
		persStatus = coreStatusToProto(pers.Status)
		persProfile = localizeAccountProfile(parseProfileJSON(pers.ProfileJSON), tr)
		statusMsg = tr(pers.StatusMessage)
		if pers.ExpiresAt != nil {
			persExp = timestamppb.New(*pers.ExpiresAt)
		}
		if pers.CheckedAt != nil {
			persChk = timestamppb.New(*pers.CheckedAt)
		}
	}

	shStatus := pluginv1.AccountStatus_ACCOUNT_STATUS_DISCONNECTED
	var shProfile *pluginv1.AccountProfile
	var shExp *timestamppb.Timestamp
	allowShared := false
	if hasSh {
		allowShared = sh.AllowSharedFallback
		if sh.SealedCredential != "" {
			shStatus = coreStatusToProto(sh.Status)
			if isAdmin || allowShared {
				shProfile = localizeAccountProfile(parseProfileJSON(sh.ProfileJSON), tr)
			}
			if sh.ExpiresAt != nil {
				shExp = timestamppb.New(*sh.ExpiresAt)
			}
		}
	}

	persActive := persStatus == pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED || persStatus == pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRING
	shActive := shStatus == pluginv1.AccountStatus_ACCOUNT_STATUS_CONNECTED || shStatus == pluginv1.AccountStatus_ACCOUNT_STATUS_EXPIRING
	usingShared := !persActive && allowShared && shActive

	b := userv1.LinkedAccount_builder{
		PluginId:            proto.String(pl.ID),
		PluginName:          proto.String(tr(pl.Name)),
		Provider:            localizeAccountProviderInfo(info, tr),
		Status:              persStatus.Enum(),
		Profile:             persProfile,
		ExpiresAt:           persExp,
		CheckedAt:           persChk,
		StatusMessage:       proto.String(statusMsg),
		Diagnostics:         localizeAccountDiagnostics(diagnostics, tr),
		UsingSharedFallback: proto.Bool(usingShared),
		SharedStatus:        shStatus.Enum(),
		SharedProfile:       shProfile,
		AllowSharedFallback: proto.Bool(allowShared),
		SharedExpiresAt:     shExp,
	}
	return b.Build()
}
