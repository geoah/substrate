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
