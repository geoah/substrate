// Package agentlambda provides the sandbox worker's narrow release client.
// One operator-configured Lambda function and one alias are its entire reach.
// Only the worker reads AWS credentials. No request accepts a URL, arbitrary
// invocation payload or AWS configuration from the guest.
package agentlambda

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"

	"github.com/geoah/substrate/internal/egress"
	"github.com/geoah/substrate/internal/strictjson"
)

const (
	maxZip      = 8 << 20
	maxResponse = 128 << 10
	maxSession  = 32 << 10
)

var (
	functionName = regexp.MustCompile(`^arn:aws:lambda:((?:af|ap|ca|eu|il|me|mx|sa|us)-[a-z]+-[1-9]):[0-9]{12}:function:[A-Za-z0-9_-]{1,64}$`)
	aliasName    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	numeric      = regexp.MustCompile(`^[0-9]+$`)
	published    = regexp.MustCompile(`^[1-9][0-9]{0,19}$`)
	revision     = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
)

type Client struct {
	arn, region, alias, credentialsFile string
	http                                *http.Client
}

type Alias struct {
	Version  string `json:"version"`
	Revision string `json:"revision"`
}

type Version struct {
	Number   string `json:"number"`
	Digest   string `json:"digest"`
	Revision string `json:"revision"`
	Ready    bool   `json:"ready"`
}

// New requires an unqualified function ARN in the commercial AWS partition.
// The credentials file is a JSON object with AccessKeyId, SecretAccessKey,
// SessionToken and an RFC 3339 Expiration. An optional Version must be 1.
// Rotate the file atomically. No SDK credential chain or command is used.
func New(functionARN, alias, credentialsFile string) (*Client, error) {
	m := functionName.FindStringSubmatch(functionARN)
	if m == nil || !aliasName.MatchString(alias) || numeric.MatchString(alias) || !filepath.IsAbs(credentialsFile) {
		return nil, errors.New("configure an unqualified commercial Lambda ARN, a named alias and an absolute session file path")
	}
	hc := egress.ConfinedClient()
	hc.Timeout = 20 * time.Second
	if transport, ok := hc.Transport.(*http.Transport); ok {
		transport.ResponseHeaderTimeout = hc.Timeout
	}
	return &Client{arn: functionARN, region: m[1], alias: alias, credentialsFile: credentialsFile, http: hc}, nil
}

func (c *Client) credentials(now time.Time) (aws.Credentials, error) {
	unavailable := errors.New("AWS Lambda session credentials unavailable, invalid or expired")
	f, err := os.Open(c.credentialsFile)
	if err != nil {
		return aws.Credentials{}, unavailable
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, maxSession+1))
	var session struct {
		Version                       *int
		AccessKeyID                   string `json:"AccessKeyId"`
		SecretAccessKey, SessionToken string
		Expiration                    time.Time
	}
	if err != nil || len(raw) > maxSession || strictjson.DecodeBytes(raw, &session, false) != nil ||
		(session.Version != nil && *session.Version != 1) || !session.Expiration.After(now) || session.Expiration.Sub(now) > 36*time.Hour {
		return aws.Credentials{}, unavailable
	}
	for _, part := range []string{session.AccessKeyID, session.SecretAccessKey, session.SessionToken} {
		if part == "" || strings.ContainsAny(part, " \r\n\t\x00") {
			return aws.Credentials{}, unavailable
		}
	}
	return aws.Credentials{
		AccessKeyID: session.AccessKeyID, SecretAccessKey: session.SecretAccessKey, SessionToken: session.SessionToken,
		CanExpire: true, Expires: session.Expiration,
	}, nil
}

// Each request signs fresh session credentials. No writes are retried here.
// Lambda can return function environment values and execution output even on
// failure. Only a status code can reach a caller's error.
func (c *Client) request(ctx context.Context, method, route string, input, output any) error {
	var payload []byte
	if input != nil {
		data, err := json.Marshal(input)
		if err != nil {
			return errors.New("invalid Lambda input")
		}
		payload = data
	}
	endpoint := "https://lambda." + c.region + ".amazonaws.com/2015-03-31/functions/" + url.QueryEscape(c.arn) + route
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("invalid Lambda request")
	}
	req.Header.Set("Content-Type", "application/json")
	if method == http.MethodPost {
		req.Header.Set("X-Amz-Invocation-Type", "RequestResponse")
	}
	now := time.Now().UTC()
	creds, err := c.credentials(now)
	if err != nil {
		return err
	}
	digest := sha256.Sum256(payload)
	if err := v4.NewSigner().SignHTTP(ctx, creds, req, hex.EncodeToString(digest[:]), "lambda", c.region, now); err != nil {
		return errors.New("cannot sign Lambda request")
	}
	res, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errors.New("AWS Lambda request failed")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("AWS Lambda returned HTTP %d", res.StatusCode)
	}
	if probe, ok := output.(*healthProbe); ok {
		return probe.verify(res)
	}
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxResponse+1))
	if err != nil || len(raw) > maxResponse || json.Unmarshal(raw, output) != nil {
		return errors.New("invalid Lambda response")
	}
	return nil
}

func (c *Client) Alias(ctx context.Context) (Alias, error) {
	return c.aliasRequest(ctx, http.MethodGet, nil)
}

// Switch moves only the configured alias, and only if the observed revision
// still matches. A lost response must be reconciled by reading Alias again.
func (c *Client) Switch(ctx context.Context, aliasRevision, number string) (Alias, error) {
	if !published.MatchString(number) || !revision.MatchString(aliasRevision) {
		return Alias{}, errors.New("alias updates require a revision and published version")
	}
	got, err := c.aliasRequest(ctx, http.MethodPut, map[string]string{"FunctionVersion": number, "RevisionId": aliasRevision})
	if err != nil {
		return Alias{}, err
	}
	if got.Version != number {
		return Alias{}, errors.New("AWS Lambda alias did not select the requested version")
	}
	return got, nil
}

func (c *Client) aliasRequest(ctx context.Context, method string, input any) (Alias, error) {
	var out struct {
		AliasARN              string `json:"AliasArn"`
		Name, FunctionVersion string
		Revision              string `json:"RevisionId"`
		RoutingConfig         struct{ AdditionalVersionWeights map[string]float64 }
	}
	if err := c.request(ctx, method, "/aliases/"+c.alias, input, &out); err != nil {
		return Alias{}, err
	}
	if out.AliasARN != c.arn+":"+c.alias || out.Name != c.alias || !published.MatchString(out.FunctionVersion) ||
		!revision.MatchString(out.Revision) || len(out.RoutingConfig.AdditionalVersionWeights) != 0 {
		return Alias{}, errors.New("expected the configured Lambda alias pointing at one published version")
	}
	return Alias{Version: out.FunctionVersion, Revision: out.Revision}, nil
}

// Version reads one published version or, for an empty number, $LATEST.
func (c *Client) Version(ctx context.Context, number string) (Version, error) {
	route := "/configuration"
	if number != "" {
		if !published.MatchString(number) {
			return Version{}, errors.New("expected a published Lambda version")
		}
		route += "?Qualifier=" + number
	} else {
		number = "$LATEST"
	}
	return c.configuration(ctx, http.MethodGet, route, number, nil)
}

// Publish updates $LATEST and creates an immutable version. The managed
// alias remains untouched. The caller must verify readiness before switching.
func (c *Client) Publish(ctx context.Context, latestRevision string, zip []byte) (Version, error) {
	if !revision.MatchString(latestRevision) || len(zip) == 0 || len(zip) > maxZip {
		return Version{}, errors.New("AWS Lambda publication requires a revision and a bounded build artifact")
	}
	in := map[string]any{"RevisionId": latestRevision, "Publish": true, "ZipFile": zip}
	got, err := c.configuration(ctx, http.MethodPut, "/code", "", in)
	if err != nil {
		return Version{}, err
	}
	digest := sha256.Sum256(zip)
	if got.Digest != hex.EncodeToString(digest[:]) {
		return Version{}, errors.New("published Lambda code differs from the requested artifact")
	}
	return got, nil
}

func (c *Client) configuration(ctx context.Context, method, route, number string, input any) (Version, error) {
	var out struct {
		FunctionARN                                   string `json:"FunctionArn"`
		Revision                                      string `json:"RevisionId"`
		CodeSHA256                                    string `json:"CodeSha256"`
		PackageType, Version, State, LastUpdateStatus string
	}
	if err := c.request(ctx, method, route, input, &out); err != nil {
		return Version{}, err
	}
	sum, err := base64.StdEncoding.Strict().DecodeString(out.CodeSHA256)
	if err != nil || len(sum) != sha256.Size || !revision.MatchString(out.Revision) || out.PackageType != "Zip" ||
		(out.FunctionARN != c.arn && out.FunctionARN != c.arn+":"+out.Version) ||
		(number != "" && out.Version != number) || (number == "" && !published.MatchString(out.Version)) {
		return Version{}, errors.New("unexpected Lambda function, version or digest")
	}
	ready := out.State == "Active" && (out.LastUpdateStatus == "Successful" || (out.LastUpdateStatus == "" && out.Version != "$LATEST"))
	return Version{Number: out.Version, Digest: hex.EncodeToString(sum), Revision: out.Revision, Ready: ready}, nil
}

// Healthy invokes the configured alias or the exact tested version. The
// function must implement an idempotent, side-effect-free health event.
func (c *Client) Healthy(ctx context.Context, qualifier, expectedVersion string) error {
	if !published.MatchString(expectedVersion) || (qualifier != c.alias && qualifier != expectedVersion) {
		return errors.New("invalid Lambda health target")
	}
	return c.request(ctx, http.MethodPost, "/invocations?Qualifier="+qualifier, map[string]bool{"health": true}, &healthProbe{expectedVersion})
}

type healthProbe struct{ expected string }

func (p *healthProbe) verify(res *http.Response) error {
	const limit = 1024
	raw, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	var result struct {
		OK bool `json:"ok"`
	}
	versions := res.Header.Values("X-Amz-Executed-Version")
	if err != nil || len(raw) > limit || len(versions) != 1 || versions[0] != p.expected ||
		len(res.Header.Values("X-Amz-Function-Error")) != 0 || strictjson.DecodeBytes(raw, &result, false) != nil || !result.OK {
		return errors.New("AWS Lambda health check did not verify the expected version")
	}
	return nil
}
