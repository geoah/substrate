"""A lamp's colour: the smart home names one #rrggbb, and a lamp takes a point of the CIE
1931 diagram.

The bundles whose lamps do hold this text, written there by `embed.py` beside it."""


def hex_of(xy):
    """A point of the CIE 1931 diagram as #rrggbb at full brightness, with the
    matrix Philips gives for its lamps."""
    if not xy or not xy.get("y"):
        return None
    x, z = xy["x"] / xy["y"], (1 - xy["x"] - xy["y"]) / xy["y"]
    linear = (1.656492 * x - 0.354851 - 0.255038 * z, 1.655397 - 0.707196 * x + 0.036152 * z,
              0.051713 * x - 0.121364 + 1.011530 * z)
    top = max(linear)
    if top <= 0:
        return None
    levels = (max(level / top, 0) for level in linear)
    return "#%02x%02x%02x" % tuple(
        round(255 * (12.92 * v if v <= 0.0031308 else 1.055 * v ** (1 / 2.4) - 0.055)) for v in levels)


def xy_of(color):
    """The point of the CIE 1931 diagram a #rrggbb names. Black names none, so it is
    taken for white."""
    levels = [int(color[n:n + 2], 16) / 255 for n in (1, 3, 5)]
    r, g, b = (v / 12.92 if v <= 0.04045 else ((v + 0.055) / 1.055) ** 2.4 for v in levels)
    if not any(levels):
        r = g = b = 1
    x = 0.664511 * r + 0.154324 * g + 0.162028 * b
    y = 0.283881 * r + 0.668433 * g + 0.047685 * b
    z = 0.000088 * r + 0.072310 * g + 0.986039 * b
    return {"x": round(x / (x + y + z), 4), "y": round(y / (x + y + z), 4)}
