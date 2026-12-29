# @substrate/chat

The conversation components used by Console. A host supplies links, stored
media, styles and event handlers. No router, API connection or credentials
are required. Install alongside React 19.

Use `ChatMessage` to render a reply. Pass `streaming` while more text can
arrive. Only the host opens a record or follows a link. The parser treats
HTML as text and accepts only web links and record references.

Pass `gallery` to render stored and HTTPS pictures together. It receives
one picture for an inline image or a group for adjacent picture-only lines.
Without it, `picture` renders stored images and `link` handles web addresses.
The host decides how to fetch images.

The composer uses `ChatMode` to choose Chat or Voice before opening a
microphone. Use `voiceModelOptions` and `chooseVoiceModel` with the models
advertised by the server. The host starts the selected call.

`useChatPictures` handles file selection, pasting, resizing and the four-picture
limit. Supply a conversation scope, a draft and a storage callback. Render
the returned input and bind pick, remove and onPaste in your composer.
The host controls when to upload and how to show previews.

## Tool lines

The server says in one line what each tool call does. `line` is on the tool
events, on each entry of a stored message's `toolCalls` and on an approval: an
icon and one sentence in three forms, `action`, `doing` and `done`
([how a call reads](https://github.com/geoah/substrate/blob/main/docs/agents.md#how-a-call-reads)).

```ts
const line = toolLine(call)
const text = line[toolLineForm({ ok: call.ok, job: call.job, held: call.held })]
```

`toolLine` returns the server's line. For a call without one, stored before the
server wrote lines or sent by an older server, it applies the server's rules to
the call's name and arguments: a kind reads as its name in words, and an
argument that `input`, the tool's schema, marks as a secret is not shown.
Without the schema, a remote tool reads as its name alone. Pass `names` to give
your kinds their own labels. `approvalLineForm` picks the form from an approval's state.
Say that a call failed or waits beside the line: the line never does.

`toolIcon` answers the icon to draw. A word it does not know is `tool`, since
the server's list may grow.

`@substrate/chat/cases/tool-lines.json` holds what each rule gives, for a
client in another language to run.
