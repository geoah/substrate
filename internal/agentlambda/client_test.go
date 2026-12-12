package agentlambda

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
)

const (
	arn         = "arn:aws:lambda:us-west-2:123456789012:function:service"
	routePrefix = "/2015-03-31/functions/"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func reply(status int, body string) *http.Response {
	return &http.Response{Header: make(http.Header), StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
}

func configure(t *testing.T) *Client {
	t.Helper()
	c, err := New(arn, "live", filepath.Join(t.TempDir(), "session"))
	if err != nil {
		t.Fatal(err)
	}
	session(t, c, "one", time.Now().Add(time.Hour))
	c.http.Transport = roundTrip(func(_ *http.Request) (*http.Response, error) {
		t.Error("unexpected AWS request")
		return nil, errors.New("no AWS transport")
	})
	return c
}

func session(t *testing.T, c *Client, token string, expires time.Time) {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"Version": 1, "AccessKeyId": "ASIAEXAMPLE", "SecretAccessKey": "test-secret", "SessionToken": token, "Expiration": expires.UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(c.credentialsFile, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func checkSignedRequest(t *testing.T, r *http.Request, token string) []byte {
	t.Helper()
	if r.URL.Scheme != "https" || r.URL.Host != "lambda.us-west-2.amazonaws.com" || !strings.HasPrefix(r.URL.EscapedPath(), routePrefix+url.QueryEscape(arn)+"/") {
		t.Fatalf("wrong Lambda endpoint: %v", r.URL)
	}
	if r.Header.Get("X-Amz-Security-Token") != token || r.Header.Get("Content-Type") != "application/json" {
		t.Fatal("unexpected session or content type")
	}
	at, err := time.Parse("20060102T150405Z", r.Header.Get("X-Amz-Date"))
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		t.Fatal(err)
	}
	copyReq, err := http.NewRequestWithContext(r.Context(), r.Method, r.URL.String(), bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	copyReq.Header.Set("Content-Type", "application/json")
	if r.Method == http.MethodPost {
		copyReq.Header.Set("X-Amz-Invocation-Type", "RequestResponse")
	}
	hash := sha256.Sum256(body)
	creds := aws.Credentials{AccessKeyID: "ASIAEXAMPLE", SecretAccessKey: "test-secret", SessionToken: token}
	if err := v4.NewSigner().SignHTTP(r.Context(), creds, copyReq, hex.EncodeToString(hash[:]), "lambda", "us-west-2", at); err != nil {
		t.Fatal(err)
	}
	if r.Header.Get("Authorization") != copyReq.Header.Get("Authorization") {
		t.Error("AWS signature did not cover the session, target and body")
	}
	return body
}

func TestReleaseRequests(t *testing.T) {
	t.Parallel()
	c := configure(t)
	zip := []byte{0, 1, 2, 0xfe}
	sha := sha256.Sum256(zip)
	token := "one"
	c.http.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		body := checkSignedRequest(t, r, token)
		q := r.URL.Query()
		var want, got map[string]any
		var result map[string]any
		key := r.Method + " " + strings.TrimPrefix(r.URL.Path, routePrefix+arn)
		switch key {
		case "GET /aliases/live", "PUT /aliases/live":
			result = map[string]any{"Name": "live", "FunctionVersion": "5", "RevisionId": "alias-1", "AliasArn": arn + ":live"}
			if r.Method == http.MethodPut {
				want = map[string]any{"RevisionId": "alias-1", "FunctionVersion": "6"}
				result["RevisionId"], result["FunctionVersion"] = "alias-2", "6"
			}
		case "GET /configuration", "PUT /code":
			result = map[string]any{
				"FunctionArn": arn, "PackageType": "Zip", "CodeSha256": base64.StdEncoding.EncodeToString(sha[:]),
				"Version": "$LATEST", "RevisionId": "code-1", "State": "Active", "LastUpdateStatus": "Successful",
				"Environment": map[string]any{"Variables": map[string]string{"KEY": "private-value"}},
			}
			if r.Method == http.MethodPut {
				want = map[string]any{"RevisionId": "code-1", "Publish": true, "ZipFile": base64.StdEncoding.EncodeToString(zip)}
				result["Version"], result["RevisionId"], result["LastUpdateStatus"] = "6", "code-2", "InProgress"
			} else if q.Get("Qualifier") == "6" {
				result["Version"], result["RevisionId"], result["FunctionArn"] = "6", "code-2", arn+":6"
				delete(result, "LastUpdateStatus")
				q.Del("Qualifier")
			}
		case "POST /invocations":
			if string(body) != `{"health":true}` || r.Header.Get("X-Amz-Invocation-Type") != "RequestResponse" ||
				(r.URL.RawQuery != "Qualifier=live" && r.URL.RawQuery != "Qualifier=6") {
				t.Fatal("unexpected invocation payload or qualifier")
			}
			resp := reply(200, `{"ok": true}`)
			resp.Header.Set("X-Amz-Executed-Version", "6")
			return resp, nil
		default:
			t.Fatalf("unexpected Lambda call %s", key)
		}
		if len(body) != 0 && json.Unmarshal(body, &got) != nil {
			t.Fatal("invalid request body")
		}
		if !reflect.DeepEqual(want, got) || len(q) != 0 {
			t.Fatalf("unexpected Lambda request %s body %v, query %v", key, got, q)
		}
		raw, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		return reply(200, string(raw)), nil
	})
	ctx := t.Context()
	alias, err := c.Alias(ctx)
	if err != nil || alias != (Alias{Version: "5", Revision: "alias-1"}) {
		t.Fatalf("alias = %+v, %v", alias, err)
	}
	token = "rotated"
	session(t, c, token, time.Now().Add(time.Hour))
	latest, err := c.Version(ctx, "")
	if err != nil || latest != (Version{Number: "$LATEST", Digest: hex.EncodeToString(sha[:]), Revision: "code-1", Ready: true}) {
		t.Fatalf("latest = %+v, %v", latest, err)
	}
	pending, err := c.Publish(ctx, latest.Revision, zip)
	if err != nil || pending.Number != "6" || pending.Ready || pending.Digest != latest.Digest {
		t.Fatalf("publish = %+v, %v", pending, err)
	}
	ready, err := c.Version(ctx, pending.Number)
	if err != nil || !ready.Ready || ready.Number != pending.Number || ready.Digest != pending.Digest {
		t.Fatalf("version = %+v, %v", ready, err)
	}
	if err := c.Healthy(ctx, ready.Number, ready.Number); err != nil {
		t.Fatal(err)
	}
	switched, err := c.Switch(ctx, alias.Revision, ready.Number)
	if err != nil || switched != (Alias{Version: "6", Revision: "alias-2"}) {
		t.Fatalf("switch = %+v, %v", switched, err)
	}
	if err := c.Healthy(ctx, "live", switched.Version); err != nil {
		t.Fatal(err)
	}
}

func TestRejectsOtherTargetsAndBadSessions(t *testing.T) {
	t.Parallel()
	for _, other := range []string{arn + ":prod", arn + "?extra=1", strings.Replace(arn, "aws:", "aws-cn:", 1), strings.Replace(arn, "us-west-2", "cn-north-1", 1), strings.Replace(arn, "us-west-2", "us-gov-west-1", 1)} {
		if _, err := New(other, "live", "/session"); err == nil {
			t.Errorf("accepted ARN %q", other)
		}
	}
	for _, alias := range []string{"", "123", "$LATEST", "../../prod", "live?token=1"} {
		if _, err := New(arn, alias, "/session"); err == nil {
			t.Errorf("accepted alias %q", alias)
		}
	}
	if _, err := New(arn, "live", "relative"); err == nil {
		t.Fatal("relative credential path")
	}
	c := configure(t)
	ctx := t.Context()
	for _, n := range []string{"prod", "0", "01", "$LATEST", "1&other=1"} {
		if _, err := c.Version(ctx, n); err == nil {
			t.Error("bad version", n)
		}
		if _, err := c.Switch(ctx, "rev", n); err == nil {
			t.Error("bad alias update", n)
		}
		if err := c.Healthy(ctx, n, "1"); err == nil {
			t.Error("bad health target", n)
		}
	}
	if _, err := c.Switch(ctx, "", "1"); err == nil {
		t.Error("unconditional alias update")
	}
	if _, err := c.Publish(ctx, "", []byte("x")); err == nil {
		t.Error("unconditional code update")
	}
	if _, err := c.Publish(ctx, "rev", make([]byte, maxZip+1)); err == nil {
		t.Error("oversized update")
	}
	for _, expiry := range []time.Time{time.Now().Add(-time.Second), time.Now().Add(37 * time.Hour)} {
		session(t, c, "temporary", expiry)
		if _, err := c.Alias(ctx); err == nil || strings.Contains(err.Error(), "temporary") {
			t.Fatal("accepted or disclosed invalid session")
		}
	}
	session(t, c, "", time.Now().Add(time.Hour))
	if _, err := c.Alias(ctx); err == nil {
		t.Fatal("missing session token")
	}
	if err := os.WriteFile(c.credentialsFile, []byte(`{"private-key":"private-value"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Alias(ctx); err == nil || strings.Contains(err.Error(), "private") {
		t.Fatal("accepted or disclosed unexpected credentials")
	}
}

func TestProbeMustVerifyExactVersionAndBody(t *testing.T) {
	t.Parallel()
	c := configure(t)
	for _, tc := range []struct {
		version, body string
		failed        bool
	}{
		{"6", `{"ok":true}`, false},
		{"", `{"ok":true}`, false},
		{"5", `{"ok":true}`, true},
		{"5", `{"ok":false}`, false},
		{"5", `{"ok":true,"secret":"private"}`, false},
		{"5", `{"ok":false,"ok":true}`, false},
		{"5", `{"OK":true}`, false},
		{"5", `{"ok":true}{}`, false},
		{"5", `{"ok":true}` + strings.Repeat(" ", 1024), false},
	} {
		c.http.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
			res := reply(200, tc.body)
			res.Header.Set("X-Amz-Executed-Version", tc.version)
			if tc.failed {
				res.Header.Set("X-Amz-Function-Error", "Unhandled")
			}
			return res, nil
		})
		if err := c.Healthy(t.Context(), "live", "5"); err == nil || strings.Contains(err.Error(), "private") {
			t.Errorf("accepted an invalid probe or exposed function output: %v", err)
		}
	}
}

func TestUnknownResultsStopWithoutRetryOrLeaks(t *testing.T) {
	t.Parallel()
	c := configure(t)
	digest := sha256.Sum256([]byte("unexpected"))
	settings := `{"FunctionArn":"` + arn + `","CodeSha256":"` + base64.StdEncoding.EncodeToString(digest[:]) + `","PackageType":"Zip","Version":"7","RevisionId":"rev","Environment":{"Variables":{"KEY":"private"}}}`
	weighted := `{"AliasArn":"` + arn + `:live","Name":"live","RevisionId":"alias-1","FunctionVersion":"7","RoutingConfig":{"AdditionalVersionWeights":{"4":0.3}}}`
	for _, test := range []struct {
		status int
		body   string
	}{
		{412, `{"Message":"private"}`}, {200, settings}, {200, weighted}, {302, ""}, {200, strings.Repeat(" ", maxResponse+1)}, {0, ""},
	} {
		count := 0
		c.http.Transport = roundTrip(func(*http.Request) (*http.Response, error) {
			count++
			if test.status == 0 {
				return nil, errors.New("private token in transport error")
			}
			res := reply(test.status, test.body)
			res.Header.Set("Location", "https://other.example/")
			return res, nil
		})
		ctx := t.Context()
		_, aliasErr := c.Alias(ctx)
		_, switchErr := c.Switch(ctx, "rev", "7")
		_, versionErr := c.Version(ctx, "6")
		_, publishErr := c.Publish(ctx, "rev", []byte("expected"))
		for _, err := range []error{aliasErr, switchErr, versionErr, publishErr} {
			if err == nil || strings.Contains(err.Error(), "private") {
				t.Fatalf("invalid response accepted or leaked: %v", err)
			}
		}
		if count != 4 {
			t.Fatalf("sent %d calls for four operations", count)
		}
	}
}
