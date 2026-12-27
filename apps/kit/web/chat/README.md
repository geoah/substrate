# @substrate/chat

The conversation components used by Console. A host supplies links, stored
media, styles and event handlers. No router, API connection or credentials
are required. Install alongside React 19.

Use `ChatMessage` to render a reply. Pass `streaming` while more text can
arrive. Only the host opens a record or follows a link. The parser treats
HTML as text and accepts only web links and record references.
