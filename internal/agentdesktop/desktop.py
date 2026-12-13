"""Private guest protocol for an offline GTK desktop. Only controls are exported."""
import hashlib
import json
import os
from pathlib import Path
import re
import subprocess
import sys
import time

import gi

gi.require_version("Atspi", "2.0")
from gi.repository import Atspi

BUS = Path("/tmp/runtime/bus")
APPS = {"calculator": ("galculator", "galculator"), "editor": ("mousepad", "org.xfce.mousepad")}
BUTTONS = set("0123456789.()+-*/=%") | {"<-", "C", "AC", "sqrt", "MS", "MR", "M+", "+/-"}


def start(app):
    """The guest's private D-Bus and X server die with the application."""
    BUS.parent.mkdir(mode=0o700)
    Path("/tmp/.config").mkdir(mode=0o700)
    BUS.write_text(os.environ["DBUS_SESSION_BUS_ADDRESS"])
    read, write = os.pipe()
    subprocess.Popen(["Xvfb", ":1", "-nolisten", "tcp", "-screen", "0", "1024x768x24",
                      "-noreset", "-displayfd", str(write)], pass_fds=[write])
    os.close(write)
    if not os.read(read, 16):
        raise RuntimeError("X server did not start")
    os.close(read)
    name = APPS[app][0]
    os.execv("/usr/bin/" + name, [name])


def visible(node):
    return node.get_state_set().contains(Atspi.StateType.SHOWING)


def children(node):
    return [node.get_child_at_index(i) for i in range(min(node.get_child_count(), 96))]


def controls(node, depth=0):
    if not node or depth > 16 or not visible(node):
        return
    role = node.get_role_name()
    if role in {"menu", "menu bar", "tool bar"}:
        return
    if role in {"text", "toggle button"}:
        yield node
        return
    for child in children(node):
        yield from controls(child, depth + 1)


def locate(app):
    """A dialog or a second app changes the permitted destination."""
    desktop = Atspi.get_desktop(0)
    apps = children(desktop)
    if len(apps) != 1 or apps[0].get_name() != APPS[app][1]:
        return None
    windows = [w for w in children(apps[0]) if w and visible(w)]
    if len(windows) != 1 or windows[0].get_role_name() != "frame":
        return None
    return windows[0]


def snapshot(app, window):
    # Retain no pixels, window titles, editor text, clipboard or arbitrary
    # accessibility strings. The digest never leaves the worker.
    text = None
    buttons = []
    state = []
    for node in controls(window):
        r = node.get_extents(Atspi.CoordType.SCREEN)
        state.append([node.get_role_name(), r.x, r.y, r.width, r.height])
        if node.get_role_name() == "text":
            if text is not None:
                raise ValueError("ambiguous text area")
            text = node
        elif app == "calculator" and node.get_name() in BUTTONS:
            buttons.append(node)
    if text is None or (app == "calculator" and not buttons):
        raise ValueError("application not ready")
    count = Atspi.Text.get_character_count(text)
    if not 0 <= count <= 16384:
        raise ValueError("text area exceeded its size limit")
    value = Atspi.Text.get_text(text, 0, count)
    labels = [b.get_name() for b in buttons]
    data = {"buttons": labels, "characters": count, "caret": Atspi.Text.get_caret_offset(text)}
    if app == "calculator" and re.fullmatch(r"[0-9.,Ee+() /*%=-]{1,80}", value):
        data["display"] = value
    state.extend([value, data, text.get_state_set().contains(Atspi.StateType.FOCUSED)])
    data["digest"] = hashlib.sha256(json.dumps(state).encode()).hexdigest()
    return data, buttons, text


def operate(request):
    app = request["app"]
    for _ in range(60):
        if BUS.is_file() and BUS.stat().st_size:
            break
        time.sleep(0.05)
    os.environ["DBUS_SESSION_BUS_ADDRESS"] = BUS.read_text()
    Atspi.init()
    for _ in range(60):
        window = locate(app)
        if window:
            break
        time.sleep(0.05)
    if not window:
        raise RuntimeError("missing destination")
    screen, buttons, text = snapshot(app, window)
    action = request["action"]
    if action == "observe":
        return screen
    if screen["digest"] != request["prior"] or time.time_ns() // 1000000 >= request["validUntil"]:
        return {"stale": True}
    if action == "click" and app == "calculator":
        index = request["target"] - 1
        if not 0 <= index < len(buttons) or buttons[index].get_name() != request["label"]:
            return {"stale": True}
        if not Atspi.Action.do_action(buttons[index], 0):
            raise ValueError("button unavailable")
    elif app == "editor" and action in {"type", "key"}:
        # The editor is the only destination for keystrokes. Its document
        # is the only text area the helper will ever address.
        if not text.get_state_set().contains(Atspi.StateType.FOCUSED):
            return {"stale": True}
        if action == "type":
            subprocess.run(["xdotool", "type", "--delay", "1", "--file", "-"],
                           input=request["text"].encode(), check=True)
        else:
            subprocess.run(["xdotool", "key", request["key"]], check=True)
    else:
        raise ValueError("unsupported action")
    return {"applied": True}


if __name__ == "__main__":
    if len(sys.argv) > 1:
        start(sys.argv[1])
    else:
        print(json.dumps(operate(json.load(sys.stdin))))
