import { recordAutomation } from "./automations"

export function mailLinksPlan(input: {
  sourceKind: string
  packageName: string
  keyword: string
}) {
  return recordAutomation(
    { ...input, property: "subject" },
    {
      kind: "shortlistentry",
      definition: {
        label: { singular: "Shortlist entry", plural: "Shortlist entries" },
        description:
          "Links from one matching email. Check the destination before opening a link.",
        displayTemplate: "{subject}",
        properties: {
          subject: { type: "string" },
          links: { type: "url", repeated: true },
          source: { type: "reference", mustExist: true, onDelete: "cascade" },
          done: { type: "bool" },
        },
      },
      callable: "collectlinks",
      description:
        "Save up to ten distinct HTTPS links from a message without fetching them.",
      label: "Collect links from messages about",
      wholeWords: true,
      // A thin message can receive its decoded body in a later sync.
      alsoWatch: "body",
      source: collectLinks,
    }
  )
}

// One write per message keeps the list together and avoids a conflict on
// one existing URL discarding the rest of a delivery. No network permission.
function collectLinks(resultKind: string) {
  return String.raw`import re
from urllib.parse import urlsplit, urlunsplit

_CANDIDATE = re.compile(r"""(?<![\w./:=+-])https://[^\s<>"'\x60]+""", re.I | re.ASCII)
_DOMAIN = re.compile(r"(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z]{2,63}")

def links_in(body):
    links = []
    for match in _CANDIDATE.finditer(body):
        raw = match.group().rstrip(".,;:!?]")
        # Drop Markdown's closing parenthesis, keeping a balanced pair in a path.
        if raw.endswith(")") and raw.count(")") > raw.count("("):
            raw = raw[:-1]
        if (len(raw) > 2048 or not raw.isascii() or not raw.isprintable()
                or "\\" in raw or re.search(r"%(?![0-9a-fA-F]{2})", raw)):
            continue
        try:
            parts = urlsplit(raw)
        except ValueError:
            continue
        # Validate the whole authority to exclude userinfo, IPs and other ports.
        host = parts.netloc.lower().removesuffix(":443")
        if (len(host) > 253 or not _DOMAIN.fullmatch(host)
                or host.endswith((".localhost", ".local", ".internal", ".home.arpa"))):
            continue
        url = urlunsplit(("https", host, parts.path or "/", parts.query, parts.fragment))
        if url not in links:
            links.append(url)
            if len(links) == 10:
                break
    return links

def main(input, host):
    record = (input.get("envelope") or {}).get("record")
    if not record:
        return {}
    props = record["properties"]
    links = links_in(props.get("body") or "")
    if links:
        source = record["kind"] + "/" + record["id"]
        host.effects.put(
            "${resultKind}", host.ids.minted(source),
            properties={"subject": props["subject"], "links": links,
                        "source": source, "done": False},
            if_version=0, on_conflict="yield")
    return {}
`
}
