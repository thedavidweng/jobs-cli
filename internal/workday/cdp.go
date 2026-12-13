package workday

import (
	"context"
	_ "embed"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/cdp"
	"github.com/go-rod/rod/lib/proto"
	"github.com/thedavidweng/jobs-cli/v2/internal/domain"
)

//go:embed inspect.js
var inspectScript string

//go:embed fill.js
var fillScript string

//go:embed bindings.json
var bindingsJSON string

type pageSnapshot struct {
	URL           string                       `json:"url"`
	Step          string                       `json:"step"`
	Pending       string                       `json:"pending"`
	Fields        []domain.ApplicationField    `json:"fields"`
	Questions     []domain.ApplicationQuestion `json:"questions"`
	Sections      []domain.ApplicationSection  `json:"sections"`
	Controls      map[string]string            `json:"controls"`
	Values        map[string]string            `json:"values"`
	Review        string                       `json:"review"`
	Receipt       string                       `json:"receipt"`
	ApplicationID string                       `json:"application_id"`
	Tasks         []string                     `json:"tasks"`
}

func (p *BrowserProvider) connect(parent context.Context, t *domain.ApplicationTarget) (*rod.Page, func(), error) {
	endpoint, err := url.Parse(p.Endpoint)
	if err != nil || (endpoint.Scheme != "http" && endpoint.Scheme != "ws") || endpoint.User != nil {
		return nil, nil, validation("--browser-endpoint must be a local http or ws CDP endpoint")
	}
	ip := net.ParseIP(endpoint.Hostname())
	if endpoint.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
		return nil, nil, validation("CDP endpoint must use a loopback host")
	}
	if p.Tab == "" {
		return nil, nil, validation("--browser-tab must identify an existing Job tab")
	}
	wsURL := p.Endpoint
	if endpoint.Scheme == "http" {
		request, err := http.NewRequestWithContext(parent, http.MethodGet, strings.TrimRight(p.Endpoint, "/")+"/json/version", http.NoBody)
		if err != nil {
			return nil, nil, err
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			return nil, nil, err
		}
		var version struct {
			URL string `json:"webSocketDebuggerUrl"`
		}
		decodeErr := json.NewDecoder(response.Body).Decode(&version)
		_ = response.Body.Close()
		if decodeErr != nil {
			return nil, nil, decodeErr
		}
		wsURL = version.URL
	}
	wsEndpoint, err := url.Parse(wsURL)
	if err != nil || wsEndpoint.Scheme != "ws" || wsEndpoint.Host != endpoint.Host {
		return nil, nil, validation("browser returned a different CDP origin")
	}
	socket := &cdp.WebSocket{}
	if err := socket.Connect(parent, wsURL, nil); err != nil {
		return nil, nil, err
	}
	stop := context.AfterFunc(parent, func() { _ = socket.Close() })
	closeConnection := func() { stop(); _ = socket.Close() }
	connection := rod.New().Context(parent).Client(cdp.New().Start(socket))
	if err := connection.Connect(); err != nil {
		closeConnection()
		return nil, nil, err
	}
	ctx, err := connection.PageFromTarget(proto.TargetTargetID(p.Tab))
	if err != nil {
		closeConnection()
		return nil, nil, err
	}
	snapshot, err := readPage(ctx)
	if err != nil {
		closeConnection()
		return nil, nil, err
	}
	expected, err := url.Parse(t.URL)
	if err != nil {
		closeConnection()
		return nil, nil, validation("invalid Application Target URL")
	}
	current, err := url.Parse(snapshot.URL)
	if err != nil || current.Scheme != expected.Scheme || current.Host != expected.Host || current.Path != expected.Path && !strings.HasPrefix(current.Path, strings.TrimRight(expected.Path, "/")+"/") {
		closeConnection()
		return nil, nil, validation("browser tab does not match this employer/site/Job; open the intended Job in that tab")
	}
	return ctx, closeConnection, nil
}

func readPage(ctx *rod.Page) (pageSnapshot, error) {
	var page pageSnapshot
	err := evaluate(ctx, inspectScript, &page, json.RawMessage(bindingsJSON))
	return page, err
}

func evaluate(page *rod.Page, function string, out any, args ...any) error {
	result, err := page.Eval(function, args...)
	if err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	return result.Value.Unmarshal(out)
}

func clickAndWait(page *rod.Page, selector, expression string, args ...any) error {
	element, err := page.Element(selector)
	if err != nil {
		return err
	}
	if err := element.Click(proto.InputMouseButtonLeft, 1); err != nil {
		return err
	}
	return page.Timeout(5 * time.Second).Wait(rod.Eval("(...args) => ("+expression+")", args...))
}

func upload(page *rod.Page, selector, path string) error {
	element, err := page.Element(selector)
	if err != nil {
		return err
	}
	return element.SetFiles([]string{path})
}

func fileDigest(page *rod.Page, selector string) (string, error) {
	result, err := page.Eval(`async (selector) => {const file=document.querySelector(selector).files[0];if(!file)return '';const digest=await crypto.subtle.digest('SHA-256',await file.arrayBuffer());return Array.from(new Uint8Array(digest),b=>b.toString(16).padStart(2,'0')).join('');}`, selector)
	if err != nil {
		return "", err
	}
	return result.Value.Str(), nil
}
