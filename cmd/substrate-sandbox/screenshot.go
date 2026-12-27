package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path"
	"strings"

	"github.com/geoah/substrate/internal/agentgithub"
	"github.com/geoah/substrate/internal/mcp"
	"github.com/geoah/substrate/internal/screenshot"
)

func (s *workspaceStore) canCapture() bool {
	return s.guests != nil && s.config.AllowExec && s.config.Worktree != nil && s.config.Worktree.Runtime != runtimeHost
}

func (s *workspaceStore) allowCapture(ctx context.Context, a workspaceArgs) error {
	dir := s.config.editableDirectory()
	if !s.canCapture() || a.Keep || variablesFrom(ctx).secret() || !agentgithub.ValidEditablePath(a.Screenshot) ||
		!strings.HasSuffix(a.Screenshot, ".png") || dir != "" && !strings.HasPrefix(a.Screenshot, dir+"/") || s.guests.leavesOut(a.Screenshot) {
		return errors.New("capture requires a prepared container, no secrets or keep, and an editable PNG path")
	}
	return nil
}

// Use the guest's bounded Git blob, never a path opened on the host. A
// capture is separate from an edit and can never pass through keepChanges.
func (w *workspace) capture(out *result, name string) {
	if name == "" {
		return
	}
	w.Screenshot = nil
	if out.ExitCode != 0 {
		return
	}
	for i, c := range out.changes {
		if c.name != name || c.mode != "100644" {
			continue
		}
		// Keep the generic advice to retry with keep=true off a PNG.
		out.changes = append(out.changes[:i], out.changes[i+1:]...)
		p, err := screenshot.Normalize(c.data)
		if err != nil {
			out.note("Screenshot unavailable. " + err.Error())
			return
		}
		w.Screenshot = p
		out.note("Screenshot saved in this draft. Use workspace_read with screenshot=" + digest(p) + " to inspect it.")
		return
	}
	out.note("No screenshot. Write a changed, non-ignored regular PNG at the requested path.")
}

func (s *workspaceStore) readScreenshot(w *workspace, a workspaceArgs) (any, error) {
	if !s.canCapture() || a.Path != "" || a.Glob != "" || a.StartLine != 0 || a.EndLine != 0 || a.Offset != 0 ||
		len(w.Screenshot) == 0 || digest(w.Screenshot) != a.Screenshot {
		return nil, errors.New("pass the latest screenshot digest alone with the task and revision")
	}
	return mcp.LargeResult{Value: map[string]any{"screenshotPNG": w.Screenshot}}, nil
}

func (s *workspaceStore) checkAttachment(w *workspace, a workspaceArgs) error {
	if !s.canCapture() || !s.config.AllowPullRequests || a.Delete || a.Content != nil || a.Replace != nil || a.Executable != nil || a.RefreshBase != "" || a.KeepBase ||
		path.Dir(a.Path) != path.Join(s.config.editableDirectory(), "screenshots") ||
		!agentgithub.ScreenshotPath(a.Path) || !screenshot.Check(w.Screenshot, a.Screenshot) {
		return errors.New("attach the latest screenshot digest alone to a new screenshots/name.png in the editable folder")
	}
	return nil
}

// Give the caller Markdown to put in the body the owner reviews. Publishing
// never rewrites that body or contacts another image host.
func (s *workspaceStore) screenshotMarkdown(w *workspace, name string) string {
	u := url.URL{Scheme: "https", Host: "github.com", Path: "/" + s.config.Repository + "/blob/substrate/" + w.Task + "/" + name, RawQuery: "raw=true"}
	return fmt.Sprintf("![%s](%s)", strings.TrimSuffix(path.Base(name), ".png"), u.String())
}
