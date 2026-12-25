package voyager

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"

	"github.com/thedavidweng/jobs-cli/v2/internal/config"
	joberrors "github.com/thedavidweng/jobs-cli/v2/internal/errors"
)

func queryGraphQL(ctx context.Context, client *http.Client, session *config.LinkedInSession, name, id string, variables any) (json.RawMessage, error) {
	encoded, err := EncodeVariables(variables)
	if err != nil {
		return nil, joberrors.New(joberrors.InternalError, "encode LinkedIn Voyager variables: "+err.Error(), joberrors.CatInternal, false, err)
	}
	u, _ := url.Parse(graphQLEndpoint)
	u.RawQuery = "queryId=" + url.QueryEscape(id) + "&queryName=" + url.QueryEscape(name) + "&variables=" + encoded
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), http.NoBody)
	if err != nil {
		return nil, joberrors.New(joberrors.InternalError, "build LinkedIn Voyager request", joberrors.CatInternal, false, err)
	}
	addHeaders(req, session)
	resp, err := client.Do(req)
	if err != nil {
		return nil, joberrors.New(joberrors.NetworkUnreachable, "LinkedIn Voyager request failed", joberrors.CatNetwork, true, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, sessionRequired("LinkedIn session was rejected; run `jobs-cli auth linkedin login`")
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		return nil, joberrors.New(joberrors.RateLimited, "LinkedIn Voyager rate limited the request", joberrors.CatNetwork, true, nil)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, joberrors.New(joberrors.APIError, fmt.Sprintf("LinkedIn Voyager returned HTTP %d", resp.StatusCode), joberrors.CatAPI, true, nil)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, joberrors.New(joberrors.NetworkUnreachable, "read LinkedIn Voyager response", joberrors.CatNetwork, true, err)
	}
	return body, nil
}

func addHeaders(req *http.Request, session *config.LinkedInSession) {
	req.Header.Set("Cookie", "li_at="+session.Cookie(config.CookieLiAt)+"; JSESSIONID="+session.Cookie(config.CookieJSessionID)+"; liap=true; lang=v=2&lang=en_US")
	req.Header.Set("csrf-token", session.CSRFTokenValue())
	req.Header.Set("x-restli-protocol-version", "2.0.0")
	req.Header.Set("x-li-lang", "en_US")
	req.Header.Set("x-li-track", `{"osName":"Android OS","osVersion":"36","clientVersion":"4.1.1209","model":"samsung_SM-S901E","displayDensity":2.625,"displayWidth":1080,"displayHeight":2340,"interfaceLocale":"en_US"}`)
	req.Header.Set("User-Agent", "com.linkedin.android/211700 (Linux; U; Android 16; en_US; SM-S901E)")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
}
