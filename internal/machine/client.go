package machine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// maxAnswer bounds what an agent answers on its own routes. A status holds
// the end of a preparation's output.
const maxAnswer = 4 << 20

// Error is an agent's refusal, in words for the owner.
type Error struct {
	Status  int
	Message string
}

func (e *Error) Error() string { return e.Message }

// Client asks an agent for what its own routes offer.
type Client struct{ Link http.RoundTripper }

func (c Client) Info(ctx context.Context) (Info, error) {
	var out Info
	err := c.do(ctx, http.MethodGet, PathInfo, nil, nil, &out)
	return out, err
}

func (c Client) Environments(ctx context.Context) ([]Status, error) {
	var out []Status
	err := c.do(ctx, http.MethodGet, PathEnvironments, nil, nil, &out)
	return out, err
}

// Put sets an environment. The headers carry what its preparation needs and
// the environment may not hold.
func (c Client) Put(ctx context.Context, id string, env Environment, headers http.Header) (Status, error) {
	var out Status
	err := c.do(ctx, http.MethodPut, environmentPath(id), env, headers, &out)
	return out, err
}

func (c Client) Prepare(ctx context.Context, id string, headers http.Header) (Status, error) {
	var out Status
	err := c.do(ctx, http.MethodPost, environmentPath(id)+PathPrepare, nil, headers, &out)
	return out, err
}

func (c Client) Delete(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, environmentPath(id), nil, nil, nil)
}

func environmentPath(id string) string { return PathEnvironments + "/" + url.PathEscape(id) }

func (c Client) do(ctx context.Context, method, path string, in any, headers http.Header, out any) error {
	var body io.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+host+path, body)
	if err != nil {
		return err
	}
	for name, values := range headers {
		req.Header[name] = values
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.Link.RoundTrip(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer+1))
	if err != nil {
		return err
	}
	if len(raw) > maxAnswer {
		return errors.New("the machine's agent answered more than expected")
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return &Error{Status: resp.StatusCode, Message: refusal(resp.StatusCode, raw)}
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return errors.New("the machine's agent gave an answer that is not understood")
	}
	return nil
}

// refusal reads an agent's error, a line of text or an object with the text
// in `error`, plain or as an object's `message`.
func refusal(status int, raw []byte) string {
	text := strings.TrimSpace(string(raw))
	var object struct {
		Error   json.RawMessage `json:"error"`
		Message string          `json:"message"`
	}
	if json.Unmarshal(raw, &object) == nil {
		var inner struct {
			Message string `json:"message"`
		}
		text = object.Message
		if json.Unmarshal(object.Error, &text) != nil && json.Unmarshal(object.Error, &inner) == nil {
			text = inner.Message
		}
	}
	if text == "" {
		return fmt.Sprintf("the machine's agent answered %d", status)
	}
	if len(text) > 2048 {
		text = strings.ToValidUTF8(text[:2048], "") + "…"
	}
	return text
}

// Transport carries the calls to URL(environment) over the link, and nothing
// else.
func Transport(link http.RoundTripper, environment string) http.RoundTripper {
	return transport{link: link, from: URL(environment), to: "http://" + host + environmentPath(environment) + PathMCP}
}

type transport struct {
	link     http.RoundTripper
	from, to string
}

func (t transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.String() != t.from {
		return nil, errors.New("this link serves one environment's tools alone")
	}
	to, err := url.Parse(t.to)
	if err != nil {
		return nil, err
	}
	out := r.Clone(r.Context())
	out.URL, out.Host = to, to.Host
	return t.link.RoundTrip(out)
}
