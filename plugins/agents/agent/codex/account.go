package codex

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"time"

	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/harness"
)

const (
	// deviceMethod signs in with a code, for a computer with no browser of its own.
	deviceMethod  = "chat-gpt-device"
	browserMethod = "chat-gpt"

	cancelLimit = 10 * time.Second
	modelPages  = 20

	signedOutText = "Authentication required"
)

var (
	signIns = []harness.AuthMethod{{ID: browserMethod, Name: "Sign in with ChatGPT"}, {ID: deviceMethod, Name: "Sign in with a code"}}

	loginKinds = map[string]string{browserMethod: "chatgpt", deviceMethod: "chatgptDeviceCode"}

	limitsNeedSignIn = regexp.MustCompile(`codex account authentication required`)
)

func signedOutError() error {
	return &harness.Error{Code: harness.CodeAuthRequired, Message: signedOutText}
}

type loginEnd struct {
	ID      string `json:"loginId"`
	Success bool   `json:"success"`
	Error   string `json:"error"`
}

// logins has the end of each sign-in: it can come before the caller knows the id.
type logins map[string]chan loginEnd

func (l *logins) of(id string) chan loginEnd {
	if *l == nil {
		*l = logins{}
	}
	if (*l)[id] == nil {
		(*l)[id] = make(chan loginEnd, 1)
	}
	return (*l)[id]
}

func (c *server) SignIn(ctx context.Context, method string, show func(harness.SignInStep) error) error {
	kind := loginKinds[method]
	if kind == "" {
		return fmt.Errorf("codex has no sign-in %q", method)
	}
	var res struct {
		ID         string `json:"loginId"`
		URL        string `json:"authUrl"`
		DevicePage string `json:"verificationUrl"`
		Code       string `json:"userCode"`
	}
	if err := c.rpc.Call(ctx, methodLogin, map[string]string{"type": kind}, &res); err != nil {
		return fmt.Errorf("%s: %w", methodLogin, err)
	}
	c.mu.Lock()
	ended := c.logins.of(res.ID)
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.logins, res.ID)
		c.mu.Unlock()
	}()
	err := show(harness.SignInStep{URL: cmp.Or(res.URL, res.DevicePage), Code: res.Code})
	if err == nil {
		select {
		case end := <-ended:
			if end.Success {
				return nil
			}
			return errors.New(cmp.Or(end.Error, "Codex did not finish the sign-in"))
		case <-c.rpc.Done():
			return acp.ErrClosed
		case <-ctx.Done():
			err = ctx.Err()
		}
	}
	stop, cancel := context.WithTimeout(context.WithoutCancel(ctx), cancelLimit)
	defer cancel()
	return errors.Join(err, c.rpc.Call(stop, methodLoginCancel, map[string]string{"loginId": res.ID}, nil))
}

// signedIn checks the account before a thread opens: with none, Codex opens it and then tries the first turn for half a minute.
func (c *server) signedIn(ctx context.Context) error {
	if in, err := c.HasAccount(ctx); err == nil && !in {
		return signedOutError()
	}
	return nil
}

// HasAccount is true also for an account with no name, such as a token, and for a Codex that needs none.
func (c *server) HasAccount(ctx context.Context) (bool, error) {
	var res struct {
		Account json.RawMessage `json:"account"`
		Needed  bool            `json:"requiresOpenaiAuth"`
	}
	if err := c.rpc.Call(ctx, methodAccount, struct{}{}, &res); err != nil {
		return false, fmt.Errorf("%s: %w", methodAccount, err)
	}
	return !res.Needed || given(res.Account), nil
}

func (c *server) accountNote(method string, params json.RawMessage) {
	switch method {
	case noteLogin:
		var end loginEnd
		if json.Unmarshal(params, &end) != nil {
			return
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		select {
		case c.logins.of(end.ID) <- end:
		default:
		}
	case noteAccount:
		c.mu.Lock()
		defer c.mu.Unlock()
		c.account, c.models = "", nil
	case noteLimits:
		var n struct {
			Limits limitSnapshot `json:"rateLimits"`
		}
		if json.Unmarshal(params, &n) != nil {
			return
		}
		c.mu.Lock()
		account := c.account
		c.mu.Unlock()
		c.events.Quota([]harness.Quota{n.Limits.quota(account, "")})
	}
}

// limitSnapshot has no credits and no spending: Clubmate shows only what a plan has left.
type limitSnapshot struct {
	ID        string       `json:"limitId"`
	Name      string       `json:"limitName"`
	Plan      string       `json:"planType"`
	Primary   *limitWindow `json:"primary"`
	Secondary *limitWindow `json:"secondary"`
}

type limitWindow struct {
	Used     *int  `json:"usedPercent"`
	Minutes  int   `json:"windowDurationMins"`
	ResetsAt int64 `json:"resetsAt"`
}

type limitsResult struct {
	Account string                   `json:"accountId"`
	Main    limitSnapshot            `json:"rateLimits"`
	ByID    map[string]limitSnapshot `json:"rateLimitsByLimitId"`
}

func (s limitSnapshot) quota(account, id string) harness.Quota {
	q := harness.Quota{Account: account, Limit: cmp.Or(s.ID, id, ID), Name: s.Name, Plan: s.Plan}
	for _, w := range []*limitWindow{s.Primary, s.Secondary} {
		if w == nil {
			continue
		}
		next := harness.Window{Minutes: w.Minutes, Used: w.Used}
		if w.ResetsAt > 0 {
			next.ResetsAt = time.Unix(w.ResetsAt, 0).UTC()
		}
		q.Windows = append(q.Windows, next)
	}
	return q
}

// quotas takes the list by id. The single limit is the same as one of them, for older clients.
func (r limitsResult) quotas() []harness.Quota {
	if len(r.ByID) == 0 {
		return []harness.Quota{r.Main.quota(r.Account, "")}
	}
	out := make([]harness.Quota, 0, len(r.ByID))
	for _, id := range slices.Sorted(maps.Keys(r.ByID)) {
		out = append(out, r.ByID[id].quota(r.Account, id))
	}
	return out
}

func (c *server) Quotas(ctx context.Context) ([]harness.Quota, error) {
	var res limitsResult
	if err := c.rpc.Call(ctx, methodLimits, struct{}{}, &res); isRefused(err, limitsNeedSignIn) {
		return nil, signedOutError()
	} else if err != nil {
		return nil, fmt.Errorf("%s: %w", methodLimits, err)
	}
	c.mu.Lock()
	c.account = res.Account
	c.mu.Unlock()
	out, email := res.quotas(), c.email(ctx)
	for i := range out {
		out[i].Email = email
	}
	return out, nil
}

// email is empty when Codex does not tell it: the limits count without it.
func (c *server) email(ctx context.Context) string {
	var res struct {
		Account struct {
			Email string `json:"email"`
		} `json:"account"`
	}
	if err := c.rpc.Call(ctx, methodAccount, struct{}{}, &res); err != nil {
		return ""
	}
	return res.Account.Email
}

// Models are the choices of a new session. The current ones are those that Codex takes by itself.
func (c *server) Models(ctx context.Context) ([]harness.ConfigOption, error) {
	models, err := c.modelList(ctx)
	if err != nil {
		return nil, err
	}
	if len(models) == 0 {
		return nil, errors.New("codex listed no models")
	}
	first := models[max(0, slices.IndexFunc(models, func(m model) bool { return m.Default }))]
	return (&thread{model: first.ID, effort: first.DefaultEffort}).options(models), nil
}

// modelList asks Codex once. It keeps nothing of a read that failed.
func (c *server) modelList(ctx context.Context) ([]model, error) {
	c.mu.Lock()
	known := c.models
	c.mu.Unlock()
	if known != nil {
		return known, nil
	}
	var all []model
	var params struct {
		Cursor string `json:"cursor,omitempty"`
	}
	for range modelPages {
		var res struct {
			Data []model `json:"data"`
			Next string  `json:"nextCursor"`
		}
		if err := c.rpc.Call(ctx, methodModels, params, &res); err != nil {
			return nil, fmt.Errorf("%s: %w", methodModels, err)
		}
		all = append(all, res.Data...)
		if params.Cursor = res.Next; res.Next == "" {
			break
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.models = all
	return all, nil
}
