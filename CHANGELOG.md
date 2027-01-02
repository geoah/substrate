# Changelog

## [0.150.0](https://github.com/geoah/substrate/compare/v0.149.0...v0.150.0) (2027-01-02)


### Added

* **agents:** external agent runtimes and EAP v1 bridge protocol ([#1991](https://github.com/geoah/substrate/issues/1991)) ([2ec8392](https://github.com/geoah/substrate/commit/2ec83927beeb9d915b74f8636acb5ab38bd959a7))

## [0.149.0](https://github.com/geoah/substrate/compare/v0.148.0...v0.149.0) (2027-01-02)


### Added

* **apps:** lay the kit's screens out on both sides of an iPhone Duo's fold ([3567f6c](https://github.com/geoah/substrate/commit/3567f6c107afbbacf645c718915b65a8c54dd5c6))
* **sync:** show the sources beside the status on an open iPhone Duo ([e64cc20](https://github.com/geoah/substrate/commit/e64cc2045a4c51c3c4f46b3a686a315342f63b79))
* **workouts:** keep the open exercise beside the session on an open iPhone Duo ([8bb4da2](https://github.com/geoah/substrate/commit/8bb4da25e26942e04e01465beb9515850a4b1779))


### Fixed

* **chat:** keep the composer's round buttons clean circles ([#1987](https://github.com/geoah/substrate/issues/1987)) ([00ab369](https://github.com/geoah/substrate/commit/00ab369d33d96a4d264bc3aa3bd945a51d411541))

## [0.148.0](https://github.com/geoah/substrate/compare/v0.147.0...v0.148.0) (2027-01-01)


### ⚠ BREAKING CHANGES

* **auth:** Stop the server and back up PostgreSQL, the data root and the archive together before upgrading. Keep the credential key separately. On first start, migration 0038 adds the token_uses table to record when a token was last used. Older servers refuse the upgraded database. To roll back, stop the new server, restore the pre-upgrade database, data root and archive together, then start the previous version with its original credential key.

### Added

* **auth:** count scheduled actions affected by revoking a sign-in, app or token ([0f9a530](https://github.com/geoah/substrate/commit/0f9a530f8f80da86be2db2c68a6e44098a571384))
* **auth:** show when a token was last used ([#1984](https://github.com/geoah/substrate/issues/1984)) ([36ef5e1](https://github.com/geoah/substrate/commit/36ef5e1f871c08d5a0c4e451acac4978473192b9))
* **console:** guide setup, teach with hands-on lessons and build with Moss ([#1985](https://github.com/geoah/substrate/issues/1985)) ([463766a](https://github.com/geoah/substrate/commit/463766a3f150763f3ea21671f845f3c5cd0736a7))


### Fixed

* **google:** remove calendar meetings that Google no longer shows ([#1980](https://github.com/geoah/substrate/issues/1980)) ([ed1baf0](https://github.com/geoah/substrate/commit/ed1baf083ee39ee025272b6170933d4381d35cab))

## [0.147.0](https://github.com/geoah/substrate/compare/v0.146.0...v0.147.0) (2026-12-30)


### ⚠ BREAKING CHANGES

* **vocabulary:** This release writes vocabulary dialect 10, so a server from before it refuses every repository this one has opened. Before upgrading, stop the server and back up the database, the data root and the archive together. To roll back, restore that copy before starting the previous server.
* **beeper:** A client that builds the id of a `beeper/message` record from the chat id and the message number finds no message stored after the upgrade. Filter on `messageId` and the chat instead. Records from before keep their id. To fetch messages that a rebuilt Beeper Desktop replaced, set `rereadMessagesFrom` on the account to a time before the rebuild and wait until `rereadMessagesDone` equals it.

### Added

* **agents:** write a sentence that says what it does on every tool call ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **api:** gzip the record, units and trait reads for clients that ask ([#1946](https://github.com/geoah/substrate/issues/1946)) ([f50f519](https://github.com/geoah/substrate/commit/f50f519c8ca88698f3f5c454fa62b2422f83d0cf))
* **apps:** install saved apps as PWAs with their own icons ([#1966](https://github.com/geoah/substrate/issues/1966)) ([69ff284](https://github.com/geoah/substrate/commit/69ff2845fbb6a97ee9041b46652a22d51e814d7f))
* **assistant:** save a correction in the turn in which the owner says it ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **chat:** send pictures and retry interrupted console reads ([#1962](https://github.com/geoah/substrate/issues/1962)) ([cec6c19](https://github.com/geoah/substrate/commit/cec6c19fbfa44ca017b5fd0ff4ee4d3ac0935e26))
* **chat:** share Console messages and controls across React apps ([#1963](https://github.com/geoah/substrate/issues/1963)) ([f259246](https://github.com/geoah/substrate/commit/f2592469b0685228ca6273f1808fa319b2fc5591))
* **chat:** share picture input and voice choices across clients ([#1967](https://github.com/geoah/substrate/issues/1967)) ([a16c8d9](https://github.com/geoah/substrate/commit/a16c8d9effa9a58cb0b7e77fa2aa46e2c6efc103))
* **cli:** request tokens for named kinds through browser approval ([#1935](https://github.com/geoah/substrate/issues/1935)) ([02eb563](https://github.com/geoah/substrate/commit/02eb563acf000364e54e9d5adaabec8c4a1491b8))
* **console:** list what packages run on a schedule ([#1957](https://github.com/geoah/substrate/issues/1957)) ([f58c490](https://github.com/geoah/substrate/commit/f58c490138e221ff093ff66e78ea01b7dd30f83e))
* **engine:** build a kind's indexes behind the apply, and only while it holds enough records ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **engine:** say when an account's newest item is from and warn of a quiet source ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **google:** send a tool to the account that has what it names ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **mcp:** keep a remote tool's title and declared line ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **records:** let clients select properties on lists and searches ([#1936](https://github.com/geoah/substrate/issues/1936)) ([9c604a1](https://github.com/geoah/substrate/commit/9c604a18d5c765e91eb7283656a0098f1720707d))
* **records:** mark partial records returned by select ([9c604a1](https://github.com/geoah/substrate/commit/9c604a18d5c765e91eb7283656a0098f1720707d))
* **runner:** let one list of a function carry its own timeout ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **scope:** allow up to 64 distinct OAuth scopes in one request ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **search:** preview matching text at its record version ([#1939](https://github.com/geoah/substrate/issues/1939)) ([5e6241d](https://github.com/geoah/substrate/commit/5e6241d63e5ca89c3760c5e3807e18fc4e3134b0))
* **substratectl:** restore a reference index with `repository reindex --references`, for the kinds that `--kind` names ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **substratectl:** say what an apply waits for and show the indexes left to build ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **tasks:** let a closed suggestion wait again ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **today:** keep a suggestion that still matters from ending by age and record what age ended ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **today:** read what answered a suggestion wherever it was said ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **triggers:** start a matching trigger when the write commits ([#1945](https://github.com/geoah/substrate/issues/1945)) ([88bd419](https://github.com/geoah/substrate/commit/88bd419610f4680c80b4ef8879f180a772b4036f))
* **vocabulary:** let a function or an agent declare how a call of it reads ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **window:** count records when no selected kind can repeat ([#1938](https://github.com/geoah/substrate/issues/1938)) ([9ac9166](https://github.com/geoah/substrate/commit/9ac9166a70552f3b4a188a76f2fa0030ee38651a))


### Fixed

* **agents:** answer a failed function without its traceback ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **assistant:** pin the newest memories when not all fit ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **beeper:** name a message by its chat, sort key and time ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **beeper:** say what a hosted server needs before Beeper can sync ([#1977](https://github.com/geoah/substrate/issues/1977)) ([940d162](https://github.com/geoah/substrate/commit/940d16243123d71c90dd42825db42736e387f517))
* **chat:** open a first chat with Moss instead of the first agent listed ([#1940](https://github.com/geoah/substrate/issues/1940)) ([dc17e9c](https://github.com/geoah/substrate/commit/dc17e9cf65c32b6062882810e40413949ae2f059))
* **console:** draw and read again only what changed in an open chat ([#1949](https://github.com/geoah/substrate/issues/1949)) ([ff14753](https://github.com/geoah/substrate/commit/ff14753e1b09130e7d9579486df598f3b1d3a2f8))
* **console:** draw only the changed messages while a chat is open ([ff14753](https://github.com/geoah/substrate/commit/ff14753e1b09130e7d9579486df598f3b1d3a2f8))
* **console:** share one change stream per tab, close it while hidden ([#1944](https://github.com/geoah/substrate/issues/1944)) ([9c9808b](https://github.com/geoah/substrate/commit/9c9808b0ba5daf15a40bfe175c6b5c74b37cc836))
* **console:** show the server's own OAuth redirect address ([#1975](https://github.com/geoah/substrate/issues/1975)) ([eaef5c2](https://github.com/geoah/substrate/commit/eaef5c29303d2aa62271e00f74556e3212af7801))
* **engine:** add to a long list of references without a lock for each entry ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **engine:** close a parked-deliveries alert once later runs succeed ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **engine:** derive the login timing hash on first use, not at init ([#1955](https://github.com/geoah/substrate/issues/1955)) ([8e5bab9](https://github.com/geoah/substrate/commit/8e5bab97be7acb0321a3b62589991bc67b0ccb5d))
* **engine:** fill an import's batches across the pieces of an archive ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **engine:** look up a message by its id in the resolution sweep ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **engine:** raise a weekly job's unfinished alert at its first run ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **engine:** read an archive pass's snapshot off the shared pool ([#1956](https://github.com/geoah/substrate/issues/1956)) ([66bf70a](https://github.com/geoah/substrate/commit/66bf70abfd7daac2a007d0292b6473f30abbca51))
* **engine:** read only a kind's own rows in a list of one kind ([#1942](https://github.com/geoah/substrate/issues/1942)) ([20a1e13](https://github.com/geoah/substrate/commit/20a1e135da9b265e4ff57294a180bf49a1275953))
* **engine:** read only one kind's entries in a feed of that kind ([#1943](https://github.com/geoah/substrate/issues/1943)) ([8baff7a](https://github.com/geoah/substrate/commit/8baff7a7fe17b5ac18d29de116b3960533d2d082))
* **engine:** say in the log what a slow write wrote ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **engine:** search and read one kind by its own indexes ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **engine:** stop a read of a background sweep after ten minutes ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **engine:** write only the archive rows a pass changes ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **google:** keep the start of a gmail delta cut between two pages ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **kit:** read the records changed while away in lists by id ([#1953](https://github.com/geoah/substrate/issues/1953)) ([d120127](https://github.com/geoah/substrate/commit/d1201271a94608dc3a5f33ddebcd932b666a6950))
* **mcp:** page oversized list and object properties as JSON ([#1932](https://github.com/geoah/substrate/issues/1932)) ([134cc28](https://github.com/geoah/substrate/commit/134cc284795de521e262702221e339c2fbbcf8df))
* **mcp:** preserve page cursors when shortening large results ([#1933](https://github.com/geoah/substrate/issues/1933)) ([5f46982](https://github.com/geoah/substrate/commit/5f46982a0495cd1f14e6d5583d2353b901d73160))
* **providers:** call an account that an organization refuses erroring, and say what to do ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **providers:** run an hourly account every hour, not every second hour ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **search:** load the hits of a ranked search in one read ([#1948](https://github.com/geoah/substrate/issues/1948)) ([40ae9cd](https://github.com/geoah/substrate/commit/40ae9cd247c98282067f66280c1ea45c78ae1fde))
* **today:** bound task checks and retry missing advice after delivery ([#1964](https://github.com/geoah/substrate/issues/1964)) ([983c76d](https://github.com/geoah/substrate/commit/983c76d0a9aadc6def5a79108eda0c059105b87d))
* **today:** include evidence from owner replies and meeting decisions ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **today:** stop keeping a suggestion because somebody else was asked ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **vocabulary:** refuse an index over more than 31 properties at the apply ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **voice:** approve only a request that was read out whole ([dcf7075](https://github.com/geoah/substrate/commit/dcf7075cc83f5f1122264dc017cb91e2a718eb9b))
* **voice:** keep turns in order and the composer still ([#1968](https://github.com/geoah/substrate/issues/1968)) ([15a9700](https://github.com/geoah/substrate/commit/15a9700f47a4eed8ca96b87d7440b9bb4f562490))
* **window:** include the start of a series with only rdates ([#1934](https://github.com/geoah/substrate/issues/1934)) ([376ffcf](https://github.com/geoah/substrate/commit/376ffcf7a6db0e2915d9ee1d66a417a6dc10c4a0))

## [0.146.0](https://github.com/geoah/substrate/compare/v0.145.0...v0.146.0) (2026-12-25)


### ⚠ BREAKING CHANGES

* **engine:** the release adds database migration 0037, and an older server refuses the database afterwards. Before you upgrade, stop every Substrate writer and take a matching copy of Postgres, the data root and the archive: that copy is the way back. The first start builds one index before the server answers its health check, and reads the table of property marks once for it. On a large repository, give the startup probe a few minutes, or the restart it causes begins the build again.

### Added

* **agents:** build a ready image on the machine for environments that name none ([ce415c9](https://github.com/geoah/substrate/commit/ce415c9cdc37f27fade34f64f2038595f2fd91db))
* **agents:** close an empty draft without an approval in auto ([ae29035](https://github.com/geoah/substrate/commit/ae290352f9bdb66b4a78404221b1d1fa04fa68a4))
* **agents:** connect the agent of a machine to its server ([fa23bbf](https://github.com/geoah/substrate/commit/fa23bbfc0a9e9e8afc6b73d47b76b6131e7e3bbf))
* **agents:** connect the server to machines that run environments ([6c66c92](https://github.com/geoah/substrate/commit/6c66c92c62bcb34ede59d5503bd14ed26fc73dfa))
* **agents:** describe saved secrets, variables and machines ([#1848](https://github.com/geoah/substrate/issues/1848)) ([4eaa678](https://github.com/geoah/substrate/commit/4eaa678aa6673149a69580279f374d361ff171bb))
* **agents:** give a sandbox's commands environment variables ([f4e2d2e](https://github.com/geoah/substrate/commit/f4e2d2e811acbd45e5ecd21b42a3870c28d5f0da))
* **agents:** install the agent of a machine with one command ([d2c9e4a](https://github.com/geoah/substrate/commit/d2c9e4ad6d46082eb2f276caf60c2486e21d7bd9))
* **agents:** keep a secret in one place and let records refer to it ([2434f6f](https://github.com/geoah/substrate/commit/2434f6fd11910de2ce309ceedd38758ac6c02bb3))
* **agents:** let a server set up environments on a machine ([0de523d](https://github.com/geoah/substrate/commit/0de523d3bfebd8b277c164ff725cea2dd72826d2))
* **agents:** let Auto start background checks without asking ([#1844](https://github.com/geoah/substrate/issues/1844)) ([3894042](https://github.com/geoah/substrate/commit/38940423bc75cb81b4d8d69412c1aa3d1dd53f8e))
* **agents:** let the owner say what should change when they decline a call ([6a57cbe](https://github.com/geoah/substrate/commit/6a57cbee6c5855a45141338c0d6b445d650a19a2))
* **agents:** let the reviewer read the draft it reviews ([#1842](https://github.com/geoah/substrate/issues/1842)) ([8e4294b](https://github.com/geoah/substrate/commit/8e4294be966acd112484fb8151dd651d80ec5608))
* **agents:** name the environment variables on an approval card ([b453ef2](https://github.com/geoah/substrate/commit/b453ef23e3b8f6c0427b9007df247a894f1fb562))
* **agents:** reach a machine over SSH or let its agent connect ([099461c](https://github.com/geoah/substrate/commit/099461c7da4fbde90c15fba86f597d0457460f3a))
* **agents:** run an environment's commands directly on a machine ([#1853](https://github.com/geoah/substrate/issues/1853)) ([00edcc8](https://github.com/geoah/substrate/commit/00edcc8c69a645eb43dc4d90485b1466f3eb8a4a))
* **agents:** run an environment's commands in agent substrate ([7bd7f25](https://github.com/geoah/substrate/commit/7bd7f2590a49fd4215db760bb15384aaaf6480ee))
* **agents:** run on Claude Opus 5.6 and Sonnet 5.6 ([#1847](https://github.com/geoah/substrate/issues/1847)) ([03456b8](https://github.com/geoah/substrate/commit/03456b8b9160ae0440ac0f1da4de311407a69a70))
* **console:** choose a voice model, start a call yourself and type while you talk ([#1820](https://github.com/geoah/substrate/issues/1820)) ([6bed6c6](https://github.com/geoah/substrate/commit/6bed6c6365670ea76579dd24d66c9e93824222e1))
* **console:** choose another model in an open chat ([#1832](https://github.com/geoah/substrate/issues/1832)) ([0617ced](https://github.com/geoah/substrate/commit/0617ced922ad8923e8ec6d45d63d61af27b489e9))
* **console:** list what agents have scheduled ([#1811](https://github.com/geoah/substrate/issues/1811)) ([9107981](https://github.com/geoah/substrate/commit/9107981042fcc14a71e75f90306913f02ccc2dac))
* **console:** save a value you already use as a secret ([f0d9c2a](https://github.com/geoah/substrate/commit/f0d9c2aceb22f1e58443043740672d5a059cd587))
* **console:** save secrets once and use them everywhere ([ffb8b93](https://github.com/geoah/substrate/commit/ffb8b9383f49a83f6ac29eb4d709cabd8ba5f6df))
* **console:** set up machines, repositories and environments ([2d359eb](https://github.com/geoah/substrate/commit/2d359eba303c53f8165411a4f726eb7625323be2))
* **engine:** end a draft when its pull request is merged ([#1835](https://github.com/geoah/substrate/issues/1835)) ([0481869](https://github.com/geoah/substrate/commit/0481869c01e97b40d955c72712c6afe0428b558e))
* **engine:** raise an alert when a connection stops working ([#1805](https://github.com/geoah/substrate/issues/1805)) ([29faa8b](https://github.com/geoah/substrate/commit/29faa8b68abc9dd8e6c841ade841b1a9fb3b8cc8))
* **engine:** show an agent why a check failed at GitHub ([#1833](https://github.com/geoah/substrate/issues/1833)) ([9dfb65d](https://github.com/geoah/substrate/commit/9dfb65d9587fd7fd93f935b23de378abeadd17af))
* **engine:** switch model between turns of an existing chat ([#1828](https://github.com/geoah/substrate/issues/1828)) ([a8f2b90](https://github.com/geoah/substrate/commit/a8f2b901bfe16aa9fd2bc0f9a56fefb2659c3189))
* **kit:** let an app write its outbox's versions at a pace ([#1822](https://github.com/geoah/substrate/issues/1822)) ([ccb485f](https://github.com/geoah/substrate/commit/ccb485fb9de7d3ca499f2eaf6206f58b6c2019a9))
* **kit:** let an app write its record cache at a pace ([#1808](https://github.com/geoah/substrate/issues/1808)) ([dfca566](https://github.com/geoah/substrate/commit/dfca566d15348c014dab661aa7d854e6152457af))
* **llm:** run on OpenAI's current models ([#1838](https://github.com/geoah/substrate/issues/1838)) ([93940f9](https://github.com/geoah/substrate/commit/93940f9a899b68aae3724a3e070752d3caa45e61))
* **machines:** read a private repository with an SSH key ([3e39ae4](https://github.com/geoah/substrate/commit/3e39ae4dffb0f0514e6b93308b6e8b70d4412f57))
* **providers:** let a Firecrawl scrape keep the whole page ([#1827](https://github.com/geoah/substrate/issues/1827)) ([c7f7117](https://github.com/geoah/substrate/commit/c7f71174d6e2ce06dd78de88c334dbddbba06462))
* **sandbox:** let a background command wait in line for a place ([7dad3cf](https://github.com/geoah/substrate/commit/7dad3cfe28d8719d7241236b6b9d0a980d73dd51))
* **sandbox:** let a command go on in the background after its call's time ([dcbecf1](https://github.com/geoah/substrate/commit/dcbecf1899b0167d04a96e897b7029966240e64b))
* **sandbox:** let several drafts of an environment work at once ([a226c17](https://github.com/geoah/substrate/commit/a226c17653ad8b3c8a06e54b6d2746f34a213e7f))
* **sandbox:** publish a draft whose check has not passed, once approved ([#1830](https://github.com/geoah/substrate/issues/1830)) ([f90ef6d](https://github.com/geoah/substrate/commit/f90ef6d3a7901d179b964e17e9069ffb068f1d3f))
* **sandbox:** take a call with an earlier revision of the same files ([24be49a](https://github.com/geoah/substrate/commit/24be49afe3fd6e339ca7317dd7e056013547db41))
* **sandbox:** take a helper's changes into the caller's draft ([5e80589](https://github.com/geoah/substrate/commit/5e8058937264cd666956a0c697f3d60654eddf08))
* **schedule:** let a follow-up wake the chat that scheduled it ([#1843](https://github.com/geoah/substrate/issues/1843)) ([414fc73](https://github.com/geoah/substrate/commit/414fc73c8d81be4d9a334958e2b47dad4d239e21))
* show pictures and files in Markdown text, tables and record pages ([#1896](https://github.com/geoah/substrate/issues/1896)) ([4546e2c](https://github.com/geoah/substrate/commit/4546e2cd09935049bec73cf05341f97456d3573f))
* **substratectl:** print the patched record with patch -o yaml|json ([#1881](https://github.com/geoah/substrate/issues/1881)) ([b632737](https://github.com/geoah/substrate/commit/b632737a73b4d4a97c1a436de9ff7efea18ef73a))
* **voice:** support OpenAI GPT-Live 1.2 as a live voice model ([#1815](https://github.com/geoah/substrate/issues/1815)) ([cec3f59](https://github.com/geoah/substrate/commit/cec3f5920436bc4dbf7b7e175cc6de1c4ca48cdb))


### Fixed

* **agents:** ask for a plan whose step the reply finished ([74c5fdd](https://github.com/geoah/substrate/commit/74c5fdd1935494233603429b6afcd7c93c3fead1))
* **agents:** count a repeated reference as no new choice of a secret ([d84324d](https://github.com/geoah/substrate/commit/d84324decd90db74094ed40f3a3d5504f9405578))
* **agents:** do not wait for a helper whose run has died ([#1906](https://github.com/geoah/substrate/issues/1906)) ([7e3f273](https://github.com/geoah/substrate/commit/7e3f27316fd43f30531d58d388148e1966c3cfb8))
* **agents:** finish what an install or a lost connection leaves behind ([e329bd0](https://github.com/geoah/substrate/commit/e329bd05d8734dd007b06398723ef805afd770f5))
* **agents:** keep an environment's secrets from what a request changes ([90cf445](https://github.com/geoah/substrate/commit/90cf4450c7cd0caab62bc4e5fc1f6f385616dc09))
* **agents:** keep an owner's secrets, approvals and machines as they left them ([3ebb83f](https://github.com/geoah/substrate/commit/3ebb83f9317a17ee85e8534cdbd987f456f29945))
* **agents:** keep one plan for one request ([#1845](https://github.com/geoah/substrate/issues/1845)) ([b3006c1](https://github.com/geoah/substrate/commit/b3006c1c7cdc410297df4e1efa06f9526182febd))
* **agents:** let a helper run single tests in its own draft ([#1913](https://github.com/geoah/substrate/issues/1913)) ([15de3f4](https://github.com/geoah/substrate/commit/15de3f496acea3bd0f78c87e001f2a90dc5565c2))
* **agents:** let a sub-agent go on after the owner's decision ([0fef7db](https://github.com/geoah/substrate/commit/0fef7dbd9f38095a68184bdc9809d95b2c5a87dd))
* **agents:** let Moss look at past problems and measure a cause ([#1846](https://github.com/geoah/substrate/issues/1846)) ([98cdf1f](https://github.com/geoah/substrate/commit/98cdf1fcbd96a2a93b18ed80401482e7505e5953))
* **agents:** raise an alert when an agent's job never finishes ([1d42cd7](https://github.com/geoah/substrate/commit/1d42cd7000a5223ca92321905d98c11ee966ba7c))
* **agents:** report an approved call that ran out of time ([#1836](https://github.com/geoah/substrate/issues/1836)) ([a8ab7ff](https://github.com/geoah/substrate/commit/a8ab7ff64a7d4803aa72a24c7c15f91eb0a27916))
* **agents:** retry a failed approval claim and say when a chat waits for the resume budget ([#1908](https://github.com/geoah/substrate/issues/1908)) ([9815b91](https://github.com/geoah/substrate/commit/9815b915943bcc30b9597d4a3331409a8a68c4b2))
* **agents:** say what became of a sandbox and of a check that stopped counting ([2f46935](https://github.com/geoah/substrate/commit/2f469351e4b40c42e84d3ec710e53af8e74a85bc))
* **agents:** say what to do when a draft, a setup or a machine no longer fits ([6ab44ec](https://github.com/geoah/substrate/commit/6ab44ec14822bcf7bcd40fdec24cb971161709a3))
* **agents:** send a reply's thinking back in its place ([#1850](https://github.com/geoah/substrate/issues/1850)) ([43042e4](https://github.com/geoah/substrate/commit/43042e4ff5966f437bbfa9ecef37e85928011a5c))
* **agents:** send built-in required fields to Anthropic and accept agent record paths ([#1895](https://github.com/geoah/substrate/issues/1895)) ([696941b](https://github.com/geoah/substrate/commit/696941bfdf7cc149c74eabb32d0e8353bdd2931b))
* **agents:** start a chat's hour of wakes anew at a person's word ([#1839](https://github.com/geoah/substrate/issues/1839)) ([2fcdc5f](https://github.com/geoah/substrate/commit/2fcdc5f7319bb5650eb4d3ba66974712dddfc6e0))
* **agents:** stop a helper's check and end a draft that was cut off ([#1909](https://github.com/geoah/substrate/issues/1909)) ([2fe8bce](https://github.com/geoah/substrate/commit/2fe8bce6edf568c906dadc23f1cea86edb788f33))
* **agents:** tell how the checks stood when a pull request ends ([8943b45](https://github.com/geoah/substrate/commit/8943b45ef2610a38288d73d8e743f5c3deb38a0a))
* **agents:** weigh a reply's kept items once when a conversation fills up ([ec28424](https://github.com/geoah/substrate/commit/ec284249516cc0a31a07349f089895360fb3c6ec))
* **api:** count an ipv6 network once and keep callbacks and revokes open under load ([84439a3](https://github.com/geoah/substrate/commit/84439a3392a0db6137389fc2ba62e0bacd4429c4))
* **cli:** exit nonzero when repository verify leaves the archive unverified ([#1882](https://github.com/geoah/substrate/issues/1882)) ([ff4d0f6](https://github.com/geoah/substrate/commit/ff4d0f6f212c7fbb45650c1184656fd17d8bd3cc))
* **console:** keep a chat at its end when a long answer arrives quickly ([#1837](https://github.com/geoah/substrate/issues/1837)) ([5551ea0](https://github.com/geoah/substrate/commit/5551ea0d9a1be38c7d9f3cbaa962eecc5d7b076c))
* **console:** keep sidebar groups expandable for single collections ([#1829](https://github.com/geoah/substrate/issues/1829)) ([fe7656e](https://github.com/geoah/substrate/commit/fe7656eb63e370fa58cb60f9fba87ccc08f62ac6))
* **console:** keep typed secrets and quiet expected refusals ([c40483a](https://github.com/geoah/substrate/commit/c40483a7bf13857b73dc07a27ee718c4d957ec90))
* **console:** keep what waits for the owner in view on a phone ([#1807](https://github.com/geoah/substrate/issues/1807)) ([3b00054](https://github.com/geoah/substrate/commit/3b00054ef9d62e52b432b62eeae88310aab8c2e7))
* **console:** lead an owner to what a machine or an environment needs ([cb20242](https://github.com/geoah/substrate/commit/cb2024282335fdff3936c2040711ea9f6e1fa843))
* **console:** say where a waiting command, an applied change and a machine's version stand ([67497a6](https://github.com/geoah/substrate/commit/67497a67fb466dabad4c05188175fbd69b2e8496))
* **console:** send what is typed in Voice, before a call and while muted ([#1823](https://github.com/geoah/substrate/issues/1823)) ([aaf6b36](https://github.com/geoah/substrate/commit/aaf6b363ab71a3e63796b95f170164d202e3a13b))
* **console:** tell helpers' requests apart and stop a chat while a helper works ([#1907](https://github.com/geoah/substrate/issues/1907)) ([a7c567a](https://github.com/geoah/substrate/commit/a7c567acb75a76503c1160638685ba8cb254f90a))
* **engine:** end a repeating schedule when its rule's count is reached ([#1818](https://github.com/geoah/substrate/issues/1818)) ([ba08a55](https://github.com/geoah/substrate/commit/ba08a555e0af1afec9664b7a36b278f2897455e3))
* **engine:** keep the archive up while functions run back to back ([#1812](https://github.com/geoah/substrate/issues/1812)) ([d233d8b](https://github.com/geoah/substrate/commit/d233d8b8589d011774196411736c5ae959e9eac8))
* **engine:** leave check counts out of a pull request event that read none ([#1858](https://github.com/geoah/substrate/issues/1858)) ([8e2fb2b](https://github.com/geoah/substrate/commit/8e2fb2b89584515ef6a4f6dc5949797d6ed3e62f))
* **engine:** let a scheduled agent run take longer than two minutes ([#1819](https://github.com/geoah/substrate/issues/1819)) ([f2b0c29](https://github.com/geoah/substrate/commit/f2b0c29d1f3f2ff88e0449f60f1e1f991226d135))
* **engine:** let an agent rename its pull request ([#1813](https://github.com/geoah/substrate/issues/1813)) ([f2d1b2c](https://github.com/geoah/substrate/commit/f2d1b2cc11941d09dbfc9b261d7b4ec6f7f8d13b))
* **engine:** retry a delivery that keeps losing its version race ([#1824](https://github.com/geoah/substrate/issues/1824)) ([cc97af3](https://github.com/geoah/substrate/commit/cc97af378b8a1548eec6591c8d15368265affbe9))
* **engine:** run a keyed function call to its end when its client leaves ([#1834](https://github.com/geoah/substrate/issues/1834)) ([a9c1dfb](https://github.com/geoah/substrate/commit/a9c1dfb2497081e33d09abc9d4370b164932ac15))
* **engine:** run the triggers of agents behind the pass ([#1825](https://github.com/geoah/substrate/issues/1825)) ([90d8b3f](https://github.com/geoah/substrate/commit/90d8b3ffb9a913b8a85f6d25f0f677182653dd7e))
* **engine:** stop a permanent delete from holding up every other write ([#1816](https://github.com/geoah/substrate/issues/1816)) ([af308e1](https://github.com/geoah/substrate/commit/af308e19401b93b448fceb59bf8fc9299d445e91))
* **engine:** stop a verify from calling a deleted record's lines missing ([#1817](https://github.com/geoah/substrate/issues/1817)) ([bc56072](https://github.com/geoah/substrate/commit/bc5607269642a6159a56979648a6c49ddfda1e36))
* **machines:** keep the connection when a large answer comes over a slow line ([d212b16](https://github.com/geoah/substrate/commit/d212b16770d5cec714eb30e90f38d494b5608091))
* **mcp:** keep renewal error causes out of a refused call's error ([38e53b4](https://github.com/geoah/substrate/commit/38e53b40131dbfabf45a0ca119cc2c6071f36123))
* **mcp:** renew an access token the server ended early and repeat the request ([1d19020](https://github.com/geoah/substrate/commit/1d19020bad23a66572d454625a3f818ec602049f))
* **sandbox:** end a command that is stopped at the moment it starts ([df75662](https://github.com/geoah/substrate/commit/df75662065c0983577c69b10a0aa700954b0b3ae))
* **sandbox:** finish an interrupted publication asked for in other words ([#1826](https://github.com/geoah/substrate/issues/1826)) ([010d6d1](https://github.com/geoah/substrate/commit/010d6d1bb09af1486adabc006b978731fd334404))
* **sandbox:** give an agent the whole of a repository's guidance ([#1821](https://github.com/geoah/substrate/issues/1821)) ([1510fee](https://github.com/geoah/substrate/commit/1510feeed36b17ef0555fbb4d343ed2c12257498))
* **sandbox:** let a worker's catalog run commands on the machine itself ([0b7eb74](https://github.com/geoah/substrate/commit/0b7eb743fa0f3ffc3a3e711b80cf561ca478c132))
* **sandbox:** name the current revision when a call carries an old one ([#1880](https://github.com/geoah/substrate/issues/1880)) ([e2480aa](https://github.com/geoah/substrate/commit/e2480aaa69d0a457ee9ad18058f89f7f20eba47a))
* **sandbox:** publish a small change to large files ([#1840](https://github.com/geoah/substrate/issues/1840)) ([b64c3c1](https://github.com/geoah/substrate/commit/b64c3c1ac224cdb837c38e2c4f28f71b0b209ee0))
* **sandbox:** run a command as people run theirs and say why a check failed ([#1841](https://github.com/geoah/substrate/issues/1841)) ([834f10f](https://github.com/geoah/substrate/commit/834f10f00349f004900c8f114880720e84504b96))
* **sandbox:** set a script's memory limit after the Go runtime is gone ([d6ea7b5](https://github.com/geoah/substrate/commit/d6ea7b544f26f76ffbaef5aba3ce95c21c9c3cdc))
* **sandbox:** watch the mise files with every image ([#1886](https://github.com/geoah/substrate/issues/1886)) ([9b7bf0b](https://github.com/geoah/substrate/commit/9b7bf0bb046fbc9930b24150d4d4c090e104cc60))
* **server:** read the scopes GitHub grants, which it joins with commas ([54720a2](https://github.com/geoah/substrate/commit/54720a26340d428125f6673684d468bfc74abef7))
* **substratectl:** refuse a key under data that no record has ([00fed23](https://github.com/geoah/substrate/commit/00fed23b668295433cea3587d881d87c121eb561))

## [0.145.0](https://github.com/geoah/substrate/compare/v0.144.0...v0.145.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **auth:** A token made in the Console on a Mac or an iPhone, or by any other app approved for full access, now ends when that app signs out, signs in again, is revoked or reaches the end of its approval. To give a script or an assistant a token that lasts, make it in a browser under Settings, or run substratectl token create. Tokens made before the upgrade keep working and are not linked to the app that made them. Review them under Settings and revoke the ones you do not recognize, or sign out everywhere to end them all. After a rollback, a token made meanwhile keeps the expiry it was given, but the older server does not promise to end it with the app, so revoke it by hand.

### Added

* **agents:** follow a published pull request until it is merged or closed ([#1774](https://github.com/geoah/substrate/issues/1774)) ([b2bcc14](https://github.com/geoah/substrate/commit/b2bcc14b762b024e1327f955bb715d39592d03dd))
* **auth:** end what an app's token mints with the app's own token ([#1757](https://github.com/geoah/substrate/issues/1757)) ([078bc5e](https://github.com/geoah/substrate/commit/078bc5ee5fa3d9ef51444e315865c91c4b42f755))
* **beeper:** edit, delete, react and mark read as the owner ([#1311](https://github.com/geoah/substrate/issues/1311)) ([73d14c6](https://github.com/geoah/substrate/commit/73d14c6d28eaf1536c05593fcac968aa43dd6061))
* **engine:** count spend by the hour and say when a cap pauses a chat ([#1787](https://github.com/geoah/substrate/issues/1787)) ([e489483](https://github.com/geoah/substrate/commit/e489483d69f8f1558d739fce30e8b47e8f4718f2))
* **engine:** let an agent's largest tool sources wait until it loads them ([#1793](https://github.com/geoah/substrate/issues/1793)) ([0e316af](https://github.com/geoah/substrate/commit/0e316af854c2803e0df5ed21b521cb421e9724ca))
* **engine:** list kinds by name under their package ([#1791](https://github.com/geoah/substrate/issues/1791)) ([8aa876a](https://github.com/geoah/substrate/commit/8aa876a9571378d8ab44e052c2997ee98dc66451))
* **engine:** make a new chat carry what most of its requests use ([#1796](https://github.com/geoah/substrate/issues/1796)) ([8339f96](https://github.com/geoah/substrate/commit/8339f96d4b811a0602fc7dc6ef75f73bbe43d3c5))
* **kit:** keep a record's labels ([#1797](https://github.com/geoah/substrate/issues/1797)) ([fdb0eb0](https://github.com/geoah/substrate/commit/fdb0eb08e2d5630ce18f384e7bb1a4084554513e))
* **metrics:** report the CPU, memory, processes and disk each repository's functions use ([#1750](https://github.com/geoah/substrate/issues/1750)) ([e40b90c](https://github.com/geoah/substrate/commit/e40b90c568b591552a6aae9faf3ee8ff4d81b144))
* **providers:** sync bank accounts and transactions through Synci ([#1638](https://github.com/geoah/substrate/issues/1638)) ([32006aa](https://github.com/geoah/substrate/commit/32006aadf7895e9e25a5268869b7688241a4d379))
* **runner:** let an operator limit the hosts function packages install from ([#1755](https://github.com/geoah/substrate/issues/1755)) ([697d7f0](https://github.com/geoah/substrate/commit/697d7f02e365d726474a91962f0d081a3164cec7))
* **sandbox:** run a draft's commands in a prepared copy of its repository ([#1784](https://github.com/geoah/substrate/issues/1784)) ([40811cd](https://github.com/geoah/substrate/commit/40811cd2ca6488627459afd7bfa84e54f20fb06d))
* **schedule:** report schedules that outlived their permission, and pause them when enforced ([#1756](https://github.com/geoah/substrate/issues/1756)) ([a9939f4](https://github.com/geoah/substrate/commit/a9939f41a751d01e6d352c7326d798c393c34749))
* **tasks:** Android draws steps under tasks and lists inside lists ([#1558](https://github.com/geoah/substrate/issues/1558)) ([9bb8220](https://github.com/geoah/substrate/commit/9bb82209ddd91cf482b603808fb6d797c02b9678))
* **tasks:** steps under tasks and lists inside lists on the web ([#1559](https://github.com/geoah/substrate/issues/1559)) ([14f25af](https://github.com/geoah/substrate/commit/14f25af3057df4d5506e67561e6e14749bb3a1be))


### Fixed

* **agents:** give sandbox work its long limits and ask for a plan early ([#1778](https://github.com/geoah/substrate/issues/1778)) ([21403fd](https://github.com/geoah/substrate/commit/21403fd61f8dbb07ed36e1ba989c595b8f5da567))
* **agents:** keep a run's write limit when its thread goes on later ([#1777](https://github.com/geoah/substrate/issues/1777)) ([3c430d0](https://github.com/geoah/substrate/commit/3c430d0cdf8d74636b0924ac09230f1942a14515))
* **agents:** publish a tested draft when its base only moved on ([#1782](https://github.com/geoah/substrate/issues/1782)) ([fcf0317](https://github.com/geoah/substrate/commit/fcf0317d90c966a4c0bbf768ce37065fa3653725))
* **agents:** refuse a new scheduled follow-up that reaches further than its caller ([#1751](https://github.com/geoah/substrate/issues/1751)) ([c0dae31](https://github.com/geoah/substrate/commit/c0dae318130b4ab288b383db11479c3ae3a0c594))
* **api:** keep a throttled caller throttled through a flood of new keys ([#1748](https://github.com/geoah/substrate/issues/1748)) ([70bf59d](https://github.com/geoah/substrate/commit/70bf59d0bbccb77b847e7297d28a204b70d0e414))
* **console:** open Settings in the sidebar like Sandboxes and highlight one row ([#1783](https://github.com/geoah/substrate/issues/1783)) ([1ea4372](https://github.com/geoah/substrate/commit/1ea4372834d536b42039e7013b1967c5855a9005))
* **engine:** ask for the plan once more when a run ends its work ([#1800](https://github.com/geoah/substrate/issues/1800)) ([1c379b9](https://github.com/geoah/substrate/commit/1c379b9cd2fcebadbaff92cf06e139bbfdab2c42))
* **engine:** compact a chat once a run had to leave results out ([#1804](https://github.com/geoah/substrate/issues/1804)) ([64a2b76](https://github.com/geoah/substrate/commit/64a2b765febc88cf62c4e262dfbf0e14db0e88b8))
* **engine:** count a plan saved again as it stands as saved ([#1801](https://github.com/geoah/substrate/issues/1801)) ([8dd2924](https://github.com/geoah/substrate/commit/8dd2924eecf5da72cc698cc375497312c01017e8))
* **engine:** find what names a file without holding up every write ([#1788](https://github.com/geoah/substrate/issues/1788)) ([d7b2cc8](https://github.com/geoah/substrate/commit/d7b2cc897587c4d4e723ba3168034b24f648e19e))
* **engine:** move pending index entries apart from the writes ([#1790](https://github.com/geoah/substrate/issues/1790)) ([a1471c2](https://github.com/geoah/substrate/commit/a1471c26617dfd903b35c3f07d691b750b19aa70))
* **engine:** read a chat back from the cache across its runs ([#1798](https://github.com/geoah/substrate/issues/1798)) ([47c925c](https://github.com/geoah/substrate/commit/47c925c7413906a4c21778bc1dde3d091257dfbe))
* **engine:** relink only mappings that changed at a boot upgrade ([#1806](https://github.com/geoah/substrate/issues/1806)) ([8be7851](https://github.com/geoah/substrate/commit/8be78517f7a1edcd2f56788cc5830f5abc8bf980))
* **engine:** send an agent to a repository's skill before it starts ([#1802](https://github.com/geoah/substrate/issues/1802)) ([d84caac](https://github.com/geoah/substrate/commit/d84caac19835d56f7228d2403af52e318a802d7e))
* **engine:** work out a mapped record once in a transaction until something moves ([#1789](https://github.com/geoah/substrate/issues/1789)) ([93b4639](https://github.com/geoah/substrate/commit/93b4639e618089466039db21c92473f430ef1085))
* **kit:** end live voice with the last view of its conversation ([#1792](https://github.com/geoah/substrate/issues/1792)) ([f438b0a](https://github.com/geoah/substrate/commit/f438b0a9a170ca707567b39f1f35f6134d91d813))
* **kit:** offer no answer to a call the server would refuse ([#1803](https://github.com/geoah/substrate/issues/1803)) ([fb39e18](https://github.com/geoah/substrate/commit/fb39e189fa3993d20ceb7fc991295891e6dd551a))
* **mcp:** keep saved credentials on same-host edits and connect to allowed servers over plain HTTP names ([#1753](https://github.com/geoah/substrate/issues/1753)) ([77be259](https://github.com/geoah/substrate/commit/77be2592112d9d51460bf0c9ff840da5973558b5))
* **mcp:** take an answer that arrived just before an SSE stream ended ([#1794](https://github.com/geoah/substrate/issues/1794)) ([588de2a](https://github.com/geoah/substrate/commit/588de2a95904e34862edb3a840fc8c15de765ccf))
* **runner:** remove a function's working directory whatever the function left in it ([#1754](https://github.com/geoah/substrate/issues/1754)) ([4bee050](https://github.com/geoah/substrate/commit/4bee050ace0480eefa450b9b244169a26f4107ed))
* **sandbox:** clear up after a fetch that was stopped ([#1786](https://github.com/geoah/substrate/issues/1786)) ([ac231f6](https://github.com/geoah/substrate/commit/ac231f681ba10b16e579004aa7dbb6821d4d2a75))

## [0.144.0](https://github.com/geoah/substrate/compare/v0.143.1...v0.144.0) (2026-12-22)


### Added

* **agents:** go on with long work in a next run by itself ([#1767](https://github.com/geoah/substrate/issues/1767)) ([20afd7d](https://github.com/geoah/substrate/commit/20afd7d6c849a1b9f81b858ec69fa9ba1e099ddc))
* **today:** change a suggested task like any other task ([#1773](https://github.com/geoah/substrate/issues/1773)) ([15e6eea](https://github.com/geoah/substrate/commit/15e6eea7ae6237e09261a37f0069ed4d4dfe09dd))


### Fixed

* **today:** keep a suggestion that was put off until it comes back ([#1770](https://github.com/geoah/substrate/issues/1770)) ([7e714b8](https://github.com/geoah/substrate/commit/7e714b85b9f5fd82bc85a08a1d0ef4d662d86e7c))

## [0.143.1](https://github.com/geoah/substrate/compare/v0.143.0...v0.143.1) (2026-12-22)


### Fixed

* **voice:** play long answers whole and show each line once ([#1768](https://github.com/geoah/substrate/issues/1768)) ([04bd280](https://github.com/geoah/substrate/commit/04bd280e3df349aae8ca1636ceb7e8e71a2b9a6d))

## [0.143.0](https://github.com/geoah/substrate/compare/v0.142.0...v0.143.0) (2026-12-22)


### Added

* **agents:** let an agent open the sandbox a request needs ([#1765](https://github.com/geoah/substrate/issues/1765)) ([47ff2e5](https://github.com/geoah/substrate/commit/47ff2e54351fb7200df09140edde838002a2cf30))
* **beeper:** report whether a sent message was delivered ([#1760](https://github.com/geoah/substrate/issues/1760)) ([efef8e0](https://github.com/geoah/substrate/commit/efef8e03335ce67767f4286b9bff3850b963c9cb))
* **sandbox:** open a draft from a goal and keep it for days ([#1762](https://github.com/geoah/substrate/issues/1762)) ([b2cd011](https://github.com/geoah/substrate/commit/b2cd01140d3c003ea48155aad52782f2639c9e15))
* **today:** the app is Mneme, on warm paper with serif titles ([#1764](https://github.com/geoah/substrate/issues/1764)) ([43e0264](https://github.com/geoah/substrate/commit/43e026422889a1f48cd0fdcf292b9933ad44c8ea))


### Fixed

* **agents:** report a merged pull request after its branch is deleted ([#1758](https://github.com/geoah/substrate/issues/1758)) ([5312e48](https://github.com/geoah/substrate/commit/5312e480f1095752caf460d683d439656794607c))

## [0.142.0](https://github.com/geoah/substrate/compare/v0.141.0...v0.142.0) (2026-12-21)


### Added

* **agents:** manage reusable environments and thread workspaces ([#1735](https://github.com/geoah/substrate/issues/1735)) ([f0b72d7](https://github.com/geoah/substrate/commit/f0b72d7613ffaefc8513e3d948d3615baee35b9e))
* **agents:** plan work, isolate helpers and verify sandbox publication ([#1734](https://github.com/geoah/substrate/issues/1734)) ([90a2b4d](https://github.com/geoah/substrate/commit/90a2b4da286d8d492325755fdee79ba3fda5b59f))
* **agents:** recover interactive chat writes and refresh drafts on the same PR ([#1746](https://github.com/geoah/substrate/issues/1746)) ([e831cbb](https://github.com/geoah/substrate/commit/e831cbbbb9aaed435c8543a1d11dcb78ef815c5b))
* **agents:** show live plans for multi-step work in chat ([#1729](https://github.com/geoah/substrate/issues/1729)) ([6012338](https://github.com/geoah/substrate/commit/6012338a42aaa75e8edd0edc370f3b769e845475))
* **roles:** restrict access to matching records and let admins manage roles and people without sign-in ([#1747](https://github.com/geoah/substrate/issues/1747)) ([25851b4](https://github.com/geoah/substrate/commit/25851b4ccad3ff4ff0976f86271a2fd318aa9c58))
* **sandbox:** add dynamic Git worktree mode for large repositories ([#1720](https://github.com/geoah/substrate/issues/1720)) ([aaa62fd](https://github.com/geoah/substrate/commit/aaa62fd3d7be83a91d505d5f37ae2dd0bfdb9201))
* **sandbox:** bind repository profiles to isolated worktree environments ([#1731](https://github.com/geoah/substrate/issues/1731)) ([5ae20c3](https://github.com/geoah/substrate/commit/5ae20c38f5a4f12d7263352775e3d5bcd0c20129))
* **sandbox:** manage agent access and open fresh Git worktrees on private VMs ([#1741](https://github.com/geoah/substrate/issues/1741)) ([4928dbc](https://github.com/geoah/substrate/commit/4928dbc95da11ea03da601e69ba08dcd015b9803))


### Fixed

* **agents:** preserve plan and helper evidence across approvals and base moves ([#1743](https://github.com/geoah/substrate/issues/1743)) ([a14d438](https://github.com/geoah/substrate/commit/a14d438353704d6508b1e3723e815e558af8813c))
* **github:** bound open pull request reconciliation across pages ([#1744](https://github.com/geoah/substrate/issues/1744)) ([4fa1b3c](https://github.com/geoah/substrate/commit/4fa1b3c41ba70c08596ad79ac0e4f2bcba20f79c))
* **mcp:** preserve the private VM runtime when refreshing checkout tools ([#1742](https://github.com/geoah/substrate/issues/1742)) ([4249e34](https://github.com/geoah/substrate/commit/4249e349380e0be3996cf2a960df7caa4c5886e9))
* **sandbox:** keep resume checkpoints readable after long command logs ([#1733](https://github.com/geoah/substrate/issues/1733)) ([c026062](https://github.com/geoah/substrate/commit/c0260624ad17ed9b183fa548a12dc49274165121))
* **sandbox:** queue checks behind detached runs and carry larger reviewed changes ([#1745](https://github.com/geoah/substrate/issues/1745)) ([da6ff0a](https://github.com/geoah/substrate/commit/da6ff0aba9daf5ddf6116241df7793fba7533c37))

## [0.141.0](https://github.com/geoah/substrate/compare/v0.140.1...v0.141.0) (2026-12-20)


### ⚠ BREAKING CHANGES

* **voice:** The Voice PE bridge now starts only on a button press. Stop the old instance, save the device configuration and keys, and follow docs/voice-pe.md to install continuous button firmware if needed. Remove --esphome-password and ESPHOME_PASSWORD, set ESPHOME_PSK for an encrypted device, use HTTPS for a remote SUBSTRATE_URL, and allow the speaker to reach the bridge on TCP 8095. Wake words and idle announcements are disabled. To roll back, restore the previous bridge, configuration and matching firmware together.
* **agents:** Back up the database and repository data together before upgrading. On first open llm 19 combines agentmodel, agentvoice and agentbudget into llm/agentoverride. Query it by agent and patch the returned ID. Use model for the chat reference, voiceProvider, voiceModel, voice and voiceMode for speech, and the existing spendCentsPerDay and voiceMinutesPerDay fields for limits. Update clients before writing and review explicit grants separately. Old grants do not carry over. Restore the paired backup to roll back.
* **server:** Before upgrading, run substratectl database check-python in the target environment and resolve dependencies without compatible wheels. Verify legacy static MCP token URLs with each provider before refresh. Serve the console, API and OAuth callback on one HTTPS origin. Pause new connections for 15 minutes and restart unfinished authorizations after the upgrade. Back up Postgres, the data root and archive with writers stopped, and keep the credential key separately. Upgrade the server, bundled console and substratectl together, then update native clients. Migration 0036 follows release acknowledgements in 0035. Earlier servers refuse the migrated database. Use 15 characters for new password-only credentials where verification is enabled. For rollback, stop writers, restore the matching backup and credential key, remove new settings, clear runtime caches and revert the server and clients together.
* **console:** Stop all Substrate writers and verify a Postgres backup with matching copies of the data root and archive. Keep the credential key safe separately. Upgrade the server and substratectl together and start the server to apply migration 0035. Earlier binaries refuse the migrated database. To roll back, stop all writers and restore the pre-upgrade copies together with their key before starting the previous server.
* **storage:** Stop all Substrate writers. Verify a pre-upgrade Postgres backup with a matching copy of the data root and archive, and secure the credential key separately. Upgrade the server and substratectl together and start the server once to apply migration 0034. Earlier binaries refuse the new schema. To roll back, stop the writers and restore those pre-upgrade copies together with their key before starting the old server. Update parsers of repository history before using the new CLI. Its columns changed and its order and share now use stored payload bytes. With -o json, bytes still measures JSON text and storedBytes measures the stored payload.

### Added

* **agents:** combine repository overrides and simplify the chat composer ([#1725](https://github.com/geoah/substrate/issues/1725)) ([ed2aff1](https://github.com/geoah/substrate/commit/ed2aff1172eab1aba02fc1d716a6c7765354009f))
* **agents:** let each repository prefer a chat model per agent ([#1724](https://github.com/geoah/substrate/issues/1724)) ([c543db6](https://github.com/geoah/substrate/commit/c543db6b0c0ec2f73678d07f0d97d78c813c20b3))
* **apps:** add dashboard search and remember view filters ([#1682](https://github.com/geoah/substrate/issues/1682)) ([5c9da55](https://github.com/geoah/substrate/commit/5c9da55d84d0b2df7e6a9cc2d2b5f20f070e9adb))
* **apps:** ship a standalone Substrate Apps image and document both web deployments ([#1688](https://github.com/geoah/substrate/issues/1688)) ([e670fae](https://github.com/geoah/substrate/commit/e670fae2cfc44502bcd23b81db780f958543ea2a))
* **console:** show additions and fixes since the last update you acknowledged ([#1685](https://github.com/geoah/substrate/issues/1685)) ([1b666d5](https://github.com/geoah/substrate/commit/1b666d569c86531acd688d4d556f0ec371a85b55))
* **recovery:** quarantine sign-ins and tokens on an offline restore ([#1699](https://github.com/geoah/substrate/issues/1699)) ([ecdb363](https://github.com/geoah/substrate/commit/ecdb363edbfaccf1628f69c79f38b0fb043e5c8b))
* **server:** harden sign-in, consent, function dependencies and shared spending ([#1701](https://github.com/geoah/substrate/issues/1701)) ([0a37453](https://github.com/geoah/substrate/commit/0a374537a43205a3eeb832ad8cf2238ace133128))
* **storage:** reduce write churn and reclaim unused Postgres space offline ([#1680](https://github.com/geoah/substrate/issues/1680)) ([a194018](https://github.com/geoah/substrate/commit/a194018966b8123630274fc6390443326b4097dd))
* **voice:** click to talk to live Moss with the Voice PE alpha bridge ([#1726](https://github.com/geoah/substrate/issues/1726)) ([3f847cb](https://github.com/geoah/substrate/commit/3f847cbd3990e66a65c849d9f4ce4b6899965d76))
* **voice:** publish the Voice PE bridge with each Substrate release ([#1727](https://github.com/geoah/substrate/issues/1727)) ([1b7c228](https://github.com/geoah/substrate/commit/1b7c2281ba4c9e9a2272cfb488894c87e4d37073))
* **webhooks:** add optional authentication policy and durable replay checks ([#1697](https://github.com/geoah/substrate/issues/1697)) ([b595519](https://github.com/geoah/substrate/commit/b5955191e8b2403b196a79b55bf4e8849d8dd6c8))


### Fixed

* **agents:** let the model choose the output limit for Moss chat replies ([#1713](https://github.com/geoah/substrate/issues/1713)) ([a48588e](https://github.com/geoah/substrate/commit/a48588ed797c59b6eef0f3ed809a6cd60e622dd1))
* **agents:** report truncated replies and prevent repeated tool writes on continue ([#1714](https://github.com/geoah/substrate/issues/1714)) ([ab0bbae](https://github.com/geoah/substrate/commit/ab0bbae5a37ca1e70e45431e4d369a788b2c1a15))
* **api,engine:** enforce read scopes across aggregate buckets, neighborhood, and host functions ([#1706](https://github.com/geoah/substrate/issues/1706)) ([ba542eb](https://github.com/geoah/substrate/commit/ba542eb373cfaeaa15b918debcbae79b154617a0))
* **api:** bound the time to read OAuth token and revocation forms ([#1686](https://github.com/geoah/substrate/issues/1686)) ([e353411](https://github.com/geoah/substrate/commit/e353411a93dd8222246c1644a4eefbf4568ee7d2))
* **api:** enforce read isolation on aggregate buckets, neighborhood, host calls, and cursors ([ba542eb](https://github.com/geoah/substrate/commit/ba542eb373cfaeaa15b918debcbae79b154617a0))
* **catalog,providers:** tighten auto-upgrade allowlists and provider URL origin checks ([#1705](https://github.com/geoah/substrate/issues/1705)) ([8142186](https://github.com/geoah/substrate/commit/8142186ae0d2315bdf67042e4504428bec13b67f))
* **cli:** read staged archive replacements when inspecting repositories ([#1722](https://github.com/geoah/substrate/issues/1722)) ([a4f6bc2](https://github.com/geoah/substrate/commit/a4f6bc24f69546cf87bd4abd3bbe41a03dcfec0b))
* **console,apps:** harden Apple Console WebView bridge and Substrate Apps prompt/image handling ([#1707](https://github.com/geoah/substrate/issues/1707)) ([ccfe652](https://github.com/geoah/substrate/commit/ccfe6520b466f42680c31ebfa7a10fa2ee50186d))
* **console:** keep records editable when origin is an enum or string ([#1704](https://github.com/geoah/substrate/issues/1704)) ([ab6a537](https://github.com/geoah/substrate/commit/ab6a537bfd581d1372b79f39d758205bdee3b8b2))
* **engine:** clear carried llm/provider apiKey when endpoint origin changes ([#1711](https://github.com/geoah/substrate/issues/1711)) ([6fb8317](https://github.com/geoah/substrate/commit/6fb8317b5c1d344acb704ca0f52bdb1361c50d10))
* **runner:** enforce function log limits in the parent ([#1692](https://github.com/geoah/substrate/issues/1692)) ([04a04bb](https://github.com/geoah/substrate/commit/04a04bbe665973518eb591d125d7366f402c9c6c))
* **runner:** isolate Python starts inside the server container ([#1719](https://github.com/geoah/substrate/issues/1719)) ([9391aba](https://github.com/geoah/substrate/commit/9391aba7fc2ce6e790beefea88969e14ade942b3))
* **sandbox,egress:** reject zoned IPv6 in hostProxy and harden function seccomp filter ([#1708](https://github.com/geoah/substrate/issues/1708)) ([0a7c825](https://github.com/geoah/substrate/commit/0a7c825653a18f0ce77f37191f8cb0a3fa5953de))
* **slack:** keep inline playlists out of file URL fields ([#1723](https://github.com/geoah/substrate/issues/1723)) ([3c0dd6c](https://github.com/geoah/substrate/commit/3c0dd6cafae0a287cd036d74578ec038ec67e82d))
* **voice:** load the live chat audio worklet under the console CSP ([#1683](https://github.com/geoah/substrate/issues/1683)) ([9432c95](https://github.com/geoah/substrate/commit/9432c95fceb32cda74c18e4e98f33e61f6e95e7f))
* **voice:** scope voice control hub, preserve app actors, and isolate daily threads ([#1709](https://github.com/geoah/substrate/issues/1709)) ([d1bd634](https://github.com/geoah/substrate/commit/d1bd63473466decac261d130140bc0b67cb687bf))
* **webhooks:** isolate sandbox watch webhooks and collapse existence oracles ([#1710](https://github.com/geoah/substrate/issues/1710)) ([2c4d8d8](https://github.com/geoah/substrate/commit/2c4d8d876fe8fc7c177e4e74e57b84c9a9c674ca))

## [0.140.1](https://github.com/geoah/substrate/compare/v0.140.0...v0.140.1) (2026-12-17)


### Fixed

* **agents:** keep record changes visible in chat and explain filtered searches ([#1677](https://github.com/geoah/substrate/issues/1677)) ([e755753](https://github.com/geoah/substrate/commit/e755753d906063b176d6f07261cb16fbc082fccc))

## [0.140.0](https://github.com/geoah/substrate/compare/v0.139.0...v0.140.0) (2026-12-16)


### ⚠ BREAKING CHANGES

* **agents:** Before upgrading, back up the database, data root and archive together. Resolve any pending tool approvals first. Older approvals lack a verifiable target and need a new request after upgrade. Use a personal sign-in to decide approvals, manage grants and set tool review. Apps cannot make those decisions. This release writes vocabulary dialect 9. To roll back, restore the database, data root and archive together from the pre-upgrade copy before starting the previous server.

### Added

* **agents:** add coding diff UI, workspace status bar, and durable async watches ([#1673](https://github.com/geoah/substrate/issues/1673)) ([2a9bd12](https://github.com/geoah/substrate/commit/2a9bd122627669edde65136f1a6777815eac4252))
* **agents:** add multi-repo environments, coder agent, and per-session config ([#1672](https://github.com/geoah/substrate/issues/1672)) ([49c4ce8](https://github.com/geoah/substrate/commit/49c4ce854cb4387bbbbe6c2f2d687c4da74c0daf))
* **agents:** add shared task tracking, tool review and optional sandbox workspaces ([#1656](https://github.com/geoah/substrate/issues/1656)) ([715f5ab](https://github.com/geoah/substrate/commit/715f5ab8d0587c18dddcebed74705ab79855bf0d))
* **beeper:** refresh mirrored chats and messages from WebSocket events ([#1666](https://github.com/geoah/substrate/issues/1666)) ([281f22e](https://github.com/geoah/substrate/commit/281f22e447dc62291da45ab28684cb877c277592))
* **console:** group sidebar collections under Your data and Providers ([#1659](https://github.com/geoah/substrate/issues/1659)) ([ee72d81](https://github.com/geoah/substrate/commit/ee72d81fdaa8b5e7e8341867cee55fdd96d53f51))
* **console:** render Markdown tables in chat ([#1652](https://github.com/geoah/substrate/issues/1652)) ([fc8882b](https://github.com/geoah/substrate/commit/fc8882b37089f977f6e23c9ddca7b8960238e8b6))
* **console:** show internal kinds on demand and jump to tables with ⌘K ([#1655](https://github.com/geoah/substrate/issues/1655)) ([fa8161c](https://github.com/geoah/substrate/commit/fa8161c7f0ba807eada94826419684c3a5b707b7))
* **health:** consolidate medical records and labs and update Workouts and Today consumers ([#1661](https://github.com/geoah/substrate/issues/1661)) ([e9ce3c9](https://github.com/geoah/substrate/commit/e9ce3c9e5adc58d2c651911b98e4a3e0d0133f61))
* **sandbox:** interactive coding workspace tools and PR iteration ([#1670](https://github.com/geoah/substrate/issues/1670)) ([9d12d95](https://github.com/geoah/substrate/commit/9d12d95cc5f6485fa87b91a9dc67f8687139ef7f))
* **sandbox:** stateful task actors, seed images, and delta PR publishing ([#1669](https://github.com/geoah/substrate/issues/1669)) ([0384ec0](https://github.com/geoah/substrate/commit/0384ec04f701161c57dd75282136de9561197b65))
* **today:** act on suggested tasks, review changes and attach evidence ([#1644](https://github.com/geoah/substrate/issues/1644)) ([4eb9a79](https://github.com/geoah/substrate/commit/4eb9a7911ee503d2e2f76ccfaea93bc699b200e0))
* **today:** draft and check private repository patches with Mneme ([#1658](https://github.com/geoah/substrate/issues/1658)) ([5ca34bd](https://github.com/geoah/substrate/commit/5ca34bdb69bfd9930c602a8a14bf988e6cb8c379))
* **today:** link reviewed sandbox work and routed T3 threads to tasks ([#1657](https://github.com/geoah/substrate/issues/1657)) ([d4caee2](https://github.com/geoah/substrate/commit/d4caee2ff1718a073a8dff2f50c79e7d155ee8ff))
* **today:** show open pull requests and agent threads under tasks ([#1660](https://github.com/geoah/substrate/issues/1660)) ([6c7b657](https://github.com/geoah/substrate/commit/6c7b657ddaaaf3265259569ef20d92a7d9e0c880))
* **voice:** support Soniox Omnio live model and per-agent voice config ([#1668](https://github.com/geoah/substrate/issues/1668)) ([10db036](https://github.com/geoah/substrate/commit/10db03697340fcc5a952e57ca6947cb1b4051fd4))


### Fixed

* **agents:** reserve the last chat turn for an answer and guide Moss through corrections ([#1676](https://github.com/geoah/substrate/issues/1676)) ([da0c489](https://github.com/geoah/substrate/commit/da0c48984d56e1f294e1513fee7253fe59ead5ba))
* **chat:** end voice sessions on sign-off and keep spoken turns visible on iOS ([#1654](https://github.com/geoah/substrate/issues/1654)) ([ba78469](https://github.com/geoah/substrate/commit/ba7846947cc5ca7e28125e959838f54ad4bc5ded))
* **console:** contain chat scrolling within the conversation transcript ([#1674](https://github.com/geoah/substrate/issues/1674)) ([9368482](https://github.com/geoah/substrate/commit/936848214e5bcd90a52d0fe14f2c720862058415))
* **site:** serve an extensionless /site/ path from its .html file ([#1637](https://github.com/geoah/substrate/issues/1637)) ([f7d8942](https://github.com/geoah/substrate/commit/f7d8942ae0a7e5f738af0ca75f1af92039140980))

## [0.139.0](https://github.com/geoah/substrate/compare/v0.138.1...v0.139.0) (2026-12-12)


### ⚠ BREAKING CHANGES

* **chat:** To keep hearing unsolicited updates, opt in on each connection with proactiveSpeech set to true in session.start or session.preferences and check the effective server response. Decide requests in the thread that offered them. Older servers lack this control, so enforce silence locally on rollback.

### Added

* **chat:** unify live voice and text activity and make spoken updates opt-in ([#1642](https://github.com/geoah/substrate/issues/1642)) ([c6f73dd](https://github.com/geoah/substrate/commit/c6f73dd890506e5204aaf0a6083f60117d220ae6))
* **console:** improve chat UX, responsive layout, shared primitives, and Paper polish ([ccca526](https://github.com/geoah/substrate/commit/ccca5269d91ffda54491ae330da75c6f5f439662))
* **console:** streamline home, record header, agents pagination, tools/providers loading, and settings navigation ([ad14bfd](https://github.com/geoah/substrate/commit/ad14bfd109e3361ecef86fb00e4669172731dc80))
* **voice:** use Gemini 4 Live with shared Moss context and interruptible audio ([#1641](https://github.com/geoah/substrate/issues/1641)) ([df820d2](https://github.com/geoah/substrate/commit/df820d2b981b7fd7420a0fdb4df2301c657cc42b))


### Fixed

* **console:** keep ancestor breadcrumbs readable and let the page's own crumb truncate first ([1bfae60](https://github.com/geoah/substrate/commit/1bfae60e0f2fc59dcaaa6c8f6d8aae82757ffb20))
* **console:** keep the transcript whole after loading earlier messages, follow the reply from a new chat, and keep pinned and archived runs in their places ([fd62600](https://github.com/geoah/substrate/commit/fd626005af8809f716bd277822065e01c1aacf0a))
* **llm,chat:** let Reflection Beam continue chats with missing reasoning ([#1640](https://github.com/geoah/substrate/issues/1640)) ([f330836](https://github.com/geoah/substrate/commit/f3308361ad7989263e183043e6f8615fb99761d1))
* **today:** surface suggested tasks in Tasks/Updates and filter stale automations ([#1633](https://github.com/geoah/substrate/issues/1633)) ([c963d41](https://github.com/geoah/substrate/commit/c963d41b14c25093dcf454a4f5e8e06395dca19d))

## [0.138.1](https://github.com/geoah/substrate/compare/v0.138.0...v0.138.1) (2026-12-11)


### Fixed

* **agents:** raise offered tools cap per run from 32 to 64 ([#1629](https://github.com/geoah/substrate/issues/1629)) ([8def731](https://github.com/geoah/substrate/commit/8def73177827b2b555c19c5db2e4e9eeb03a00b3))

## [0.138.0](https://github.com/geoah/substrate/compare/v0.137.0...v0.138.0) (2026-12-11)


### Added

* **assistant,today,mcp,tasks:** prefer Beam models, MCP globs, solo Ashby prep, and list routing fields ([#1627](https://github.com/geoah/substrate/issues/1627)) ([4087f60](https://github.com/geoah/substrate/commit/4087f60a9bdac3a8631e3f9eba65529d071d4b9a))

## [0.137.0](https://github.com/geoah/substrate/compare/v0.136.1...v0.137.0) (2026-12-10)


### ⚠ BREAKING CHANGES

* **apps,api,console:** The A2UI applets runtime, /api/v1/applets routes, seeded substrate.reamde.dev/applets package, MCP applets tool/guide, Moss's designer subagent, and console /applets and /a/ views are removed (applets is listed in removedFeatures; GET /api/v1/images remains as the images feature). Use Substrate Apps (apps/apps/web) against ~/apps instead.

### Added

* **apps,api,console:** replace A2UI applets with OpenUI Substrate Apps ([#1623](https://github.com/geoah/substrate/issues/1623)) ([467bda8](https://github.com/geoah/substrate/commit/467bda84ad2fa933d8d5867c1bfd13a8bea6d335))
* **engine,cli:** verify repositories without holding a Postgres transaction and add offline archive verify ([#1625](https://github.com/geoah/substrate/issues/1625)) ([935260d](https://github.com/geoah/substrate/commit/935260d47add69a9da7464ea955b74409aad5702))


### Fixed

* **console:** link inline recordview table rows and separate views from properties ([#1626](https://github.com/geoah/substrate/issues/1626)) ([27838f8](https://github.com/geoah/substrate/commit/27838f8259022551178f0ab610fa502a35ec1ad9))

## [0.136.1](https://github.com/geoah/substrate/compare/v0.136.0...v0.136.1) (2026-12-10)


### Fixed

* **today,engine:** pass meeting records in chat turn context and resolve recurring occurrences ([#1622](https://github.com/geoah/substrate/issues/1622)) ([5c41edc](https://github.com/geoah/substrate/commit/5c41edcb7e31194720087495e61dfa04f36a368c))
* **today,voice,chat:** fix Gemini Live model, voice error banner, panel chrome/sizing, and multi-block selection ([6934090](https://github.com/geoah/substrate/commit/6934090e200d8d7760e8c0ac70fc703d5b93bcd3))
* **today,voice,chat:** fix Gemini Live model, voice error banner, panel layout, and multi-block text selection ([#1620](https://github.com/geoah/substrate/issues/1620)) ([6934090](https://github.com/geoah/substrate/commit/6934090e200d8d7760e8c0ac70fc703d5b93bcd3))

## [0.136.0](https://github.com/geoah/substrate/compare/v0.135.2...v0.136.0) (2026-12-10)


### Added

* **console,assistant:** unify Tools row list, add custom AI provider dialog, and raise Moss turn deadline ([#1618](https://github.com/geoah/substrate/issues/1618)) ([4ad2b40](https://github.com/geoah/substrate/commit/4ad2b40255946d282f2f57b2fabe25f47be5c85c))

## [0.135.2](https://github.com/geoah/substrate/compare/v0.135.1...v0.135.2) (2026-12-10)


### Fixed

* **today:** show meeting prep context and attachment fallback instead of "Not here" ([#1616](https://github.com/geoah/substrate/issues/1616)) ([3ebc3e1](https://github.com/geoah/substrate/commit/3ebc3e1b8d7879cbe2932a481c52aefedcb4a699))

## [0.135.1](https://github.com/geoah/substrate/compare/v0.135.0...v0.135.1) (2026-12-09)


### Fixed

* **today:** type-erase DayScreen and Island subtrees to prevent iOS launch stack overflow ([#1614](https://github.com/geoah/substrate/issues/1614)) ([e8cc162](https://github.com/geoah/substrate/commit/e8cc16287d6fe2d643c0d2f6e7e834d5e2e43f4e))

## [0.135.0](https://github.com/geoah/substrate/compare/v0.134.1...v0.135.0) (2026-12-09)


### Added

* **today,kit:** iPadOS chat shortcuts, canonical citations, living brief, and linked agent threads ([#1613](https://github.com/geoah/substrate/issues/1613)) ([a2ec71a](https://github.com/geoah/substrate/commit/a2ec71aff55450c9ab702faa21a78a522d65fae3))
* **voice:** add inline live bidirectional voice for Moss ([#1610](https://github.com/geoah/substrate/issues/1610)) ([dc6c0d2](https://github.com/geoah/substrate/commit/dc6c0d29e7877915581ac00f3ecaf79152f13573))


### Fixed

* **engine:** prevent resume assistant prefill and reserve subagent synthesis turn ([#1612](https://github.com/geoah/substrate/issues/1612)) ([384f60f](https://github.com/geoah/substrate/commit/384f60f77a4da7de0429d2af7f4897ae99442b14))

## [0.134.1](https://github.com/geoah/substrate/compare/v0.134.0...v0.134.1) (2026-12-09)


### Fixed

* **github:** reconcile open pull requests outside search window ([#1608](https://github.com/geoah/substrate/issues/1608)) ([177a75a](https://github.com/geoah/substrate/commit/177a75afedf9a6171c59396be2982f8aedad3351))
* **today:** fix task/suggestion actions, runtime freeze, and watch storm ([#1607](https://github.com/geoah/substrate/issues/1607)) ([0df8114](https://github.com/geoah/substrate/commit/0df81145c74f7ad90213303748217f43553761a2))

## [0.134.0](https://github.com/geoah/substrate/compare/v0.133.0...v0.134.0) (2026-12-09)


### Added

* **today:** render day-level morning brief attachment in Today column ([#1605](https://github.com/geoah/substrate/issues/1605)) ([018ec9e](https://github.com/geoah/substrate/commit/018ec9e534ca8365ea9c5606b848a16429fff8c8))

## [0.133.0](https://github.com/geoah/substrate/compare/v0.132.0...v0.133.0) (2026-12-09)


### Added

* **today:** redesign 3-column workspace with inline contexts, actions, and playbooks ([#1604](https://github.com/geoah/substrate/issues/1604)) ([f1f10de](https://github.com/geoah/substrate/commit/f1f10deab4265eae6275140ff1ce97308f47db9c))


### Fixed

* **catalog:** admit single-segment triggers in published closures and drop built-in hubrisvoice ([#1602](https://github.com/geoah/substrate/issues/1602)) ([7bf88b7](https://github.com/geoah/substrate/commit/7bf88b794762195e64d00e2096b97495fd7d0fe2))

## [0.132.0](https://github.com/geoah/substrate/compare/v0.131.0...v0.132.0) (2026-12-08)


### Added

* **hubrisvoice:** add Hubris Voice webhook provider for transcripts and dictations ([#1588](https://github.com/geoah/substrate/issues/1588)) ([1b0dda6](https://github.com/geoah/substrate/commit/1b0dda6b6505836bf934c79dd5fe766b82a5d1a1))
* **mcp:** fix OAuth resource URLs, redesign Providers MCP/Models UI, and add agent MCP access editor ([#1598](https://github.com/geoah/substrate/issues/1598)) ([06dda0d](https://github.com/geoah/substrate/commit/06dda0d3fb8bd177538ac2d618f34dcb038b64d7))
* **today:** surface project briefs in Updates, add thumbs countdown, and clean up picker ([#1599](https://github.com/geoah/substrate/issues/1599)) ([8ab75d0](https://github.com/geoah/substrate/commit/8ab75d028d01d8ec1200e497bb8eef3fad127e2c))


### Fixed

* **llm:** preserve reasoning_content across OpenAI tool turns ([#1601](https://github.com/geoah/substrate/issues/1601)) ([346dffa](https://github.com/geoah/substrate/commit/346dffaf5cb109fb4fc4749b478758c25f3a813b))

## [0.131.0](https://github.com/geoah/substrate/compare/v0.130.1...v0.131.0) (2026-12-08)


### Added

* **engine:** add general-purpose MCP client and agent-scheduled actions ([#1594](https://github.com/geoah/substrate/issues/1594)) ([29a186b](https://github.com/geoah/substrate/commit/29a186bc67f6c34a04e8eddb7314c5ca75314a5f))
* **today:** add nested project workspace, living briefs, scheduled actions, and T3 dispatch ([#1595](https://github.com/geoah/substrate/issues/1595)) ([945729d](https://github.com/geoah/substrate/commit/945729d879b825708d9b7102ebb400b1740368eb))

## [0.130.1](https://github.com/geoah/substrate/compare/v0.130.0...v0.130.1) (2026-12-07)


### Fixed

* **today:** stop waiting sessions from evicting suggestions in Island Needs You ([#1592](https://github.com/geoah/substrate/issues/1592)) ([7b40ae1](https://github.com/geoah/substrate/commit/7b40ae18f474e1b3895f521ea37651786a529b07))

## [0.130.0](https://github.com/geoah/substrate/compare/v0.129.0...v0.130.0) (2026-12-07)


### Added

* **today,slack,google:** surface fresh asks in Today, checker, Slack, and Google sync ([#1591](https://github.com/geoah/substrate/issues/1591)) ([ac3431e](https://github.com/geoah/substrate/commit/ac3431efc7c15d9e36396925933b8b431ef9ae55))


### Fixed

* **today:** surface checked due suggestions under Next rule 1 ([#1589](https://github.com/geoah/substrate/issues/1589)) ([a4d9073](https://github.com/geoah/substrate/commit/a4d907326f5fb3edc8cb7c5d6b8c32b408bc4b46))

## [0.129.0](https://github.com/geoah/substrate/compare/v0.128.0...v0.129.0) (2026-12-07)


### Added

* **today:** add global filters, panel focus blur setting, and dismiss on outside click or Esc ([#1579](https://github.com/geoah/substrate/issues/1579)) ([20f16eb](https://github.com/geoah/substrate/commit/20f16eb9f0f8d11cb1a57b8c54298c2b5d6fb265))
* **today:** island UI, provider URL hydrators, and temporal neighborhood query ([#1576](https://github.com/geoah/substrate/issues/1576)) ([ea8adc0](https://github.com/geoah/substrate/commit/ea8adc04465025d1f8fe32d43e0c14c2d8f2cde7))
* **today:** keep Schedule unfiltered, rename Filters to Focus, and persist Focus state ([#1582](https://github.com/geoah/substrate/issues/1582)) ([9b8e935](https://github.com/geoah/substrate/commit/9b8e935c090fc794f461148ef3caf07b962914a3))
* **today:** one row for a task on every list, and next says when it holds more ([c04a23b](https://github.com/geoah/substrate/commit/c04a23bb4fa9de10f4327df8820fec2f8fb4c342))
* **today:** schema-driven prep actions & macOS layout test fixes ([#1587](https://github.com/geoah/substrate/issues/1587)) ([501e8f5](https://github.com/geoah/substrate/commit/501e8f5b26f043f18a77f8bfc73a0494d629b8af))
* **today:** schema-driven prep actions and macOS layout test fixes ([501e8f5](https://github.com/geoah/substrate/commit/501e8f5b26f043f18a77f8bfc73a0494d629b8af))
* **today:** the day is three named parts, updates, next and today ([66f6324](https://github.com/geoah/substrate/commit/66f6324e5e33b62e5c0f155121b75b54de2d4f43))
* **today:** unify column headers and move priorities into global filters ([#1580](https://github.com/geoah/substrate/issues/1580)) ([85c8ebc](https://github.com/geoah/substrate/commit/85c8ebce508bb566d7eb87ffc194910d7186edb6))
* **today:** unify project flags into priorities and support additive project+priority filters ([#1581](https://github.com/geoah/substrate/issues/1581)) ([dca32bc](https://github.com/geoah/substrate/commit/dca32bcbcbd0ef6f0f195298d49660c8d599a95d))


### Fixed

* **today,ci:** coalesce routine suggestion re-checks and fix audit + providers e2e ([#1583](https://github.com/geoah/substrate/issues/1583)) ([5d27573](https://github.com/geoah/substrate/commit/5d27573438fe78216736892c0ddc543b9de2f34e))
* **today:** every example in the tests, comments and documents takes a fixture's invented name ([#1572](https://github.com/geoah/substrate/issues/1572)) ([ecb557d](https://github.com/geoah/substrate/commit/ecb557d8e7a3b1334c59be77dcad59f29ea50035))
* **today:** pass source.url string to pane.openURL in IslandInspector ([#1577](https://github.com/geoah/substrate/issues/1577)) ([d30d21a](https://github.com/geoah/substrate/commit/d30d21abf78733d488c29ca92c6d3a09849da6b1))

## [0.128.0](https://github.com/geoah/substrate/compare/v0.127.0...v0.128.0) (2026-12-03)


### Added

* **tasks:** a task holds subtasks and a list holds lists (tasks package version 6) ([#1557](https://github.com/geoah/substrate/issues/1557)) ([74366e5](https://github.com/geoah/substrate/commit/74366e5abe2f65eb31f8e8a81a663d0b65d60288))
* **tasks:** steps under tasks and lists inside lists in TasksKit, the contract and the Apple app ([#1560](https://github.com/geoah/substrate/issues/1560)) ([65af4f4](https://github.com/geoah/substrate/commit/65af4f46cebf911e87bcad1a68a662dba4cfd2fb))
* **today:** a 1:1 shows one open task, and a suggestion fades after seven quiet days (today package version 7) ([05c69bf](https://github.com/geoah/substrate/commit/05c69bfc1522890ecf96c84a1464d0d61c5880a8))
* **today:** a meeting shows only what its dossier admits, and suggestions are grouped by Moss's verdict ([4ab22c4](https://github.com/geoah/substrate/commit/4ab22c49862821d0acfd668aa2cfe1d5f51ed7a9))
* **today:** next leads the day, a task says where it starts, a reply is sent from its row, and a wide window has three columns ([6b1375e](https://github.com/geoah/substrate/commit/6b1375e1ec173d640f041e08fd2f8269fd6b9d66))
* **today:** package 9, where each thing starts, and the chat provider's live read ([#1569](https://github.com/geoah/substrate/issues/1569)) ([f8feed3](https://github.com/geoah/substrate/commit/f8feed3222ecd0504003c4926187d60756fe17fd))
* **today:** projects inside projects and a task's steps ([#1563](https://github.com/geoah/substrate/issues/1563)) ([3d8c1bf](https://github.com/geoah/substrate/commit/3d8c1bfa0cae59284d97512f888aa8571749c8eb))
* **today:** what is attached to a meeting and said of a suggestion is checked against its source (today package version 5) ([0769b8f](https://github.com/geoah/substrate/commit/0769b8f3675beff7b179b01af0bd2d1db0d2af42))


### Fixed

* **engine:** the changelog's head is read from its newest entry, so a plan made for a small repository no longer scans a large one ([#1570](https://github.com/geoah/substrate/issues/1570)) ([3f9667b](https://github.com/geoah/substrate/commit/3f9667ba9b6c01f04794457f41b117be77f5411b))
* **today:** a 1:1 lists only what the other person asked for ([2f8c5b2](https://github.com/geoah/substrate/commit/2f8c5b2d201df947304ed7bbfe0642daabfb7f81))
* **today:** what a review of the package found before the merge ([b6d16e3](https://github.com/geoah/substrate/commit/b6d16e37c0241ba121b511fe020a225428aaccfc))

## [0.127.0](https://github.com/geoah/substrate/compare/v0.126.0...v0.127.0) (2026-11-30)


### Added

* speech to text through the substrate, and one library for it in the apps ([#1553](https://github.com/geoah/substrate/issues/1553)) ([6a2521b](https://github.com/geoah/substrate/commit/6a2521b96f1346bf8440442f0b05f143ae6361c7))
* **today:** the Mac has the conversation's column, a text size, and Settings in its toolbar ([#1555](https://github.com/geoah/substrate/issues/1555)) ([f2555ce](https://github.com/geoah/substrate/commit/f2555ce5526556c0ae3a72ca0efa7a975b1098be))


### Fixed

* **apps:** a Mac sign-in no longer stops the app when the browser hands it back ([#1554](https://github.com/geoah/substrate/issues/1554)) ([9a2e163](https://github.com/geoah/substrate/commit/9a2e163dfe8e3c433601caa9462789baeed9479d))
* **apps:** the speech library builds on Linux again ([#1562](https://github.com/geoah/substrate/issues/1562)) ([6e90a92](https://github.com/geoah/substrate/commit/6e90a92430149c8959681213c0b2cbbbee6036a3))
* **google:** a deleted repeating meeting leaves the day, and an hourly sync runs every hour ([#1561](https://github.com/geoah/substrate/issues/1561)) ([fcd40ff](https://github.com/geoah/substrate/commit/fcd40ff802b2a2e367f1269dc1c8342f8055848e))

## [0.126.0](https://github.com/geoah/substrate/compare/v0.125.0...v0.126.0) (2026-11-30)


### Added

* **today:** the microphone listens on the device, a tap or a hold, with the keyboard down ([3dd28b1](https://github.com/geoah/substrate/commit/3dd28b104392cd28aa8e04240da4d3634c5b774e))


### Fixed

* **console:** avoid a stale transaction when focusing Markdown in Safari ([#1546](https://github.com/geoah/substrate/issues/1546)) ([595b5e8](https://github.com/geoah/substrate/commit/595b5e8d9c629a63fdb671ea1a479e09e8efe4f2))

## [0.125.0](https://github.com/geoah/substrate/compare/v0.124.1...v0.125.0) (2026-11-26)


### Added

* **apps:** a conversation in another app is sent with what it is about, and is found again from any device ([25486d9](https://github.com/geoah/substrate/commit/25486d93be9e3e9f3bc30bdb7e1d52f58620de35))
* **apps:** one conversation of the chat can be shown inside another app ([9f5d6c1](https://github.com/geoah/substrate/commit/9f5d6c1a1bb2942b53ef647d276d3fc15b3b6068))
* **today:** a task, a project, a person and a meeting open their own conversation in the chat's screen, and another device finds it ([c0faf72](https://github.com/geoah/substrate/commit/c0faf7216321cc002eb99c553dba8940a697bb52))
* **today:** a timeline's lines link to their sources and are grouped by day and by source ([faa14c9](https://github.com/geoah/substrate/commit/faa14c9b839f411bc0d7f3fd4ba6c7e634ca004e))
* **today:** home-screen widgets for what is now and next, the tasks and the meetings ([ef2d321](https://github.com/geoah/substrate/commit/ef2d3217e30e204e6a5804262ad8979916b2e6ca))
* **today:** overlapping meetings are two tied lines, and a task opens what it was made from ([9921f50](https://github.com/geoah/substrate/commit/9921f50f762119a1c5fcfec44538fd0177a13f79))
* **today:** panels are seen to open, close, arrive and leave ([dc8da58](https://github.com/geoah/substrate/commit/dc8da580900e78bae5ca90617a286b38b5c5ac73))
* **today:** the conversation has a column of its own beside the day where the window has the room ([fc987c1](https://github.com/geoah/substrate/commit/fc987c14d1b271b31bb8c2ee7bc387dd2dc64e5b))
* **today:** the conversation is a card on the day's ground, and every column's first card stands at one height ([d438847](https://github.com/geoah/substrate/commit/d43884782da89274a2cd5aa5a621c608259fb4f3))
* **today:** the day's conversation with Moss opens in the chat's own screen ([66a9afa](https://github.com/geoah/substrate/commit/66a9afa39643588f5a432821afc1d3c1fa108ee5))
* **today:** what is said to Moss is a conversation it remembers ([f34b0cb](https://github.com/geoah/substrate/commit/f34b0cb94036bd705d87cc189eb470f86cbb2569))


### Fixed

* **agents:** a function an agent runs writes its own package's internal kinds under the agent's glob ([#1544](https://github.com/geoah/substrate/issues/1544)) ([a103d9f](https://github.com/geoah/substrate/commit/a103d9f6cb9031b49e4e0baaaf90103d6da790b5))
* **apps:** a build Apple updates shows its version alone in About, holds no feed check, and carries a privacy manifest ([#1532](https://github.com/geoah/substrate/issues/1532)) ([9d2fa58](https://github.com/geoah/substrate/commit/9d2fa58a389df47ce8f486481eaa6b22f83e273c))
* **apps:** a conversation an app shows as its own says what it is before its first message, and stands in the app's navigation stack ([e2f08b8](https://github.com/geoah/substrate/commit/e2f08b8ef18f91db44bf2c5c3940a5d42efd0a2e))
* **kit:** an older look at the outbox no longer undoes writes queued since ([5a7ad92](https://github.com/geoah/substrate/commit/5a7ad92e3786e53459f13e695d67e730389c0d4a))
* **today:** a line's link says Open where its place is said right above it ([81e3f84](https://github.com/geoah/substrate/commit/81e3f8436fa1f5c87ee3ab3ce7590b1e06c52241))
* **today:** a log taken back is purged, so its occurrence can be logged again ([64d8c19](https://github.com/geoah/substrate/commit/64d8c1989bd98986a6834f91f40276ec9a6d7b42))
* **today:** a tick is a box, empty while its thing is open and filled once it is finished ([8d4a857](https://github.com/geoah/substrate/commit/8d4a857db7f7004a0517c871ef29c041ff16252f))
* **today:** every closed line of the day stands on one grid, with its marks on its first line ([7e7b34c](https://github.com/geoah/substrate/commit/7e7b34c2ddbc3d5122e77ada07fd1b7ed59e4177))
* **today:** the conversation's column leaves the keyboard down, keeps its field at the bottom, and the day keeps its place through a fold or a turn ([a3531bc](https://github.com/geoah/substrate/commit/a3531bc0bbe778105d066db46f425f96fe596bc8))
* **today:** the widgets are rows alone, small and in the order of the day ([48f8a97](https://github.com/geoah/substrate/commit/48f8a9743bdfe43bfec47f92e4ccde0af322f597))
* **today:** the widgets' day travels in the app's Keychain group, not an App Group ([08a730e](https://github.com/geoah/substrate/commit/08a730e4042744c1b817bc3bc466c1f5d8b77ec9))
* **today:** what a routine left yesterday is listed line by line, and a skip is said as one ([3ff814b](https://github.com/geoah/substrate/commit/3ff814b659414a2c4a0656f11739d852d1d14f6d))
* **today:** what waits before a meeting opens to its rows ([639f17e](https://github.com/geoah/substrate/commit/639f17e622b98f12b575b1041aa6367449623817))

## [0.124.1](https://github.com/geoah/substrate/compare/v0.124.0...v0.124.1) (2026-11-22)


### Fixed

* **apps:** read a bundle id's capabilities without a limit, which App Store Connect refuses there ([35060b9](https://github.com/geoah/substrate/commit/35060b9e26ad3b6c38736f69f75031f0365a4486))
* **notion:** write a column's width ratio as a decimal's string, so a page with a sized column no longer parks its sync ([8d217e8](https://github.com/geoah/substrate/commit/8d217e8683a490166d3c393a0832b9f429dc7aa4))

## [0.124.0](https://github.com/geoah/substrate/compare/v0.123.1...v0.124.0) (2026-11-22)


### ⚠ BREAKING CHANGES

* **engine:** repository migration 15 closes the rollback. Take the copy docs/operations.md asks for before the upgrade: once this release has opened a repository, an older server refuses it ("the repository recorded migrations this binary does not carry"), and that copy is the only way back. Expect the first open of a repository with many agent threads to take longer before it serves: the migration writes one changelog line for each settled thread a chat list shows and one for each such thread and person, in one transaction, about 20 seconds for 5,000 threads and four people. There is nothing else to do: every chat from before the upgrade reads as read for every person, and a client from before this release works as it did.
* **vocabulary:** the vocabulary dialect is 6, so a server from before this release refuses a repository this one has opened, and from this release the history of trigger runs and alerts is kept seven days.
* **kinds:** from this release a trigger's own history is kept seven days: a delivery line or an edit of a trigger older than a week becomes the compaction pass's to take, and goes when a pass reaches it. A pass works a little of each interval and a long history takes many passes, and a line a parked failure, a parked webhook fire or the webhook spool holds stays until the hold ends; `substratectl repository history` shows what the pass has done and what it holds back.
* **engine:** the compaction pass now compacts a record a package ships as it compacts any other, and keeps the deletion of one, and of a bundle record, as its one deletion's line with no value instead of keeping its whole history. The seeded kinds keep all their history by their retention, so for them only `repository compact` and a deleted record's history change; an installed package's data records are compacted by their kind's retention. Each repository's first open under this release lowers the pass's forgetting mark once (repository migration 14), and its next pass reads every deletion again. 1. Back up the database and the data root before the upgrade. 2. Nothing else to run. To keep an installed package's data records    whole, start the server with `SUBSTRATE_COMPACTION_INTERVAL=off`,    then `substratectl apply -f` a `substrate.reamde.dev/core/retention`    record for each such kind, with `appliesTo: {ref:    substrate.reamde.dev/core/kind/<the kind>}` and `retention: all`    (docs/vocabulary.md shows one whole), and start it again without the    variable. 3. Rollback: stop the server and restore the database and data root    copied in step 1. An earlier binary refuses a repository whose ledger    records repository migration 14.
* **engine:** the changelog dialect goes up to 8, so a server from before this release refuses every repository this one has opened, and a permanent delete now erases the record's history, which cannot be brought back but from a copy taken before it. 1. Back up the database and the data root before the upgrade. 2. A client that reads a permanent delete's reply may meet `erasure`; one    that offers the forget verb checks the `records` feature for revision 7.    After the upgrade an erasure waits until the compaction pass has    derived the history's index (one pass, an hour by default, or more on    a long history); the reply says so, and `finish` does not pass it. 3. A retry under an Idempotency-Key whose record was erased answers a    conflict saying the outcome went with the history, instead of the    stored outcome. 4. Rollback: stop the server and restore the database and data root    copied in step 1. The previous release refuses a repository at    dialect 8.
* **engine:** from this release a background pass compacts what is past each kind's retention, and, where SUBSTRATE_DELETIONS_KEPT sets how long, forgets every record purged longer ago than that. With the shipped retentions, every kind a person writes and every provider's mirror of an outside service keep all of their history, and the bookkeeping kinds 7 days (core's run records, alerts and triggers, a sync's progress through one item and Apple Health's delivery receipt), each record keeping its latest state; every deletion is kept unless SUBSTRATE_DELETIONS_KEPT is set, and then the forgetting takes a purged record whatever its kind keeps, a mirror's included. A pass works at most two minutes, about half of them pauses, and runs every SUBSTRATE_COMPACTION_INTERVAL (an hour by default, a minute at least), so after the upgrade a long history is brought within its retention over many passes, days or weeks at the default; nothing is lost by the wait, and a lower interval shortens it. A client that resumes from before a forgotten deletion is told `410 compacted`. 1. Back up the database and the data root before the upgrade. History the    pass compacts or forgets cannot be brought back but from that copy. 2. To forget a record purged longer ago than a period, set    SUBSTRATE_DELETIONS_KEPT to that duration (720h is 30 days); to keep a    kind's history longer, write a `core/retention` record for it; to run no    pass at all, set SUBSTRATE_COMPACTION_INTERVAL=off; to bring a long    history within its retention sooner, set it lower, a minute at least. 3. A client that keeps a watch position recovers from `410 compacted` as    it does for a stale generation: it lists again from the first page and    watches from the head and generation the answer names. 4. Rollback: stop the server and restore the database and data root copied    in step 1. The previous release does not read the new tables; a history    the pass shortened stays short.
* **engine:** from this release a background pass compacts what is past each kind's retention, and, where SUBSTRATE_DELETIONS_KEPT sets how long, forgets every record purged longer ago than that. With the shipped retentions, every kind a person writes and every provider's mirror of an outside service keep all of their history, and the bookkeeping kinds 7 days (core's run records, alerts and triggers, a sync's progress through one item and Apple Health's delivery receipt), each record keeping its latest state; every deletion is kept unless SUBSTRATE_DELETIONS_KEPT is set, and then the forgetting takes a purged record whatever its kind keeps, a mirror's included. A pass works at most two minutes, about half of them pauses, and runs every SUBSTRATE_COMPACTION_INTERVAL (an hour by default, a minute at least), so after the upgrade a long history is brought within its retention over many passes, days or weeks at the default; nothing is lost by the wait, and a lower interval shortens it. A client that resumes from before a forgotten deletion is told `410 compacted`. 1. Back up the database and the data root before the upgrade. History the    pass compacts or forgets cannot be brought back but from that copy. 2. To forget a record purged longer ago than a period, set    SUBSTRATE_DELETIONS_KEPT to that duration (720h is 30 days); to keep a    kind's history longer, write a `core/retention` record for it; to run no    pass at all, set SUBSTRATE_COMPACTION_INTERVAL=off; to bring a long    history within its retention sooner, set it lower, a minute at least. 3. A client that keeps a watch position recovers from `410 compacted` as    it does for a stale generation: it lists again from the first page and    watches from the head and generation the answer names. 4. Rollback: stop the server and restore the database and data root copied    in step 1. The previous release does not read the new tables; a history    the pass shortened stays short.
* **engine:** the changelog dialect goes up, so the previous release refuses every repository this one has opened, and a compacted history has gaps between its seqs. 1. Nothing to run: the first boot of this release raises each repository's    changelog dialect, rewriting no line, and the archive's next pass says    so in its manifest. 2. A client of the change feed may meet `affected[].state` (changefeed    revision 4) and, after a compaction, gaps between seqs, and a record's    creation read on its newest line. A client that resumes by seq and    fetches each affected record needs no change. 3. Rollback: stop the server and restore the database and the data root    copied before the upgrade. The previous release refuses a repository at    the new dialect.
* **api:** a short repository name is completed under the server's configured public host, never the address a request reached; a new name under localhost or an IP address is refused outside development; a repository may be renamed, its old name resolving for 90 days; and the metrics label a repository by its id.
* **engine:** a repository's own kinds, packages, declarations and scopes are stored and answered as `~/…` instead of `<name>/…`.
* **auth:** what a hand may write is the one check's. 1. A function or an agent whose `permissions.writes` reaches a control    kind only through a glob (`*`, `<authority>/*`,    `<authority>/<package>/*`) is refused that write with `403    not_permitted`: list each control kind it writes by its reference    (`substrate.reamde.dev/core/trigger`,    `substrate.reamde.dev/llm/provider`, a package's account or input    kind). Every shipped package names its own. A policy    (`substrate.reamde.dev/core/recordpatchpolicy`) is no such kind:    installed code never writes one, whatever it names, and an admin    writes it. 2. An agent an app's token starts reads and writes only what the app's    scopes also reach; a write beyond them is refused `403    not_permitted`, and a read beyond them answers the agent the same.    Approve the app again with the scopes its agents' work needs. The    Workouts coach writes what the Workouts app writes and is unaffected. 3. An agent's `propose` of a `patch` or a `delete` of a kind its    `permissions.reads` does not list answers `<kind> is not in the reads    allowlist`: list the kind under its reads. The readinglist sample's    curator does from sample version 15; take the upgrade the catalog    offers. 4. An ask, an approval or a background job left waiting from before this    release is refused when it is answered, approved or settled, and its    conversation is told to ask again: nothing recorded whose rules held    it. Ask the agent again. 5. Upgrading needs no other step: every person of an existing repository    becomes an admin at the repository's first open under this release,    and every token keeps the access it had. A rollback restores the    backup taken before the upgrade: a server from before this release    does not carry the repository migration this one records.
* **auth:** a sign-in names a person. Upgrade the server before its clients: a client from before this release cannot sign in to a server after it, whose door refuses a body without `identity`. Of this release's clients, the console and the Swift kit's password door (Chat, Sync) send the older body to a server whose `auth` is below revision 3, and sign in to both; `substratectl` speaks the new door alone, so an older server takes an older `substratectl`. An app's sign-in through the authorization flow is unchanged on either side. 1. Stop the server, take the backup (`docs/operations.md`, Backups), and    start this release. The boot gives every repository its person, named    after the repository, with the same password and second factor; nobody    chooses anything. A rollback restores the backup taken before: a server    from before this release does not read the identity tables, and the    repositories' credential records are purged at their first open. 2. A script calling `POST /login`, `/register`, `/register/enroll`,    `/password`, `/totp/enroll`, `/totp` or `/signout/everywhere` renames the    body's `repository` to `identity` (the value stays the same: every    existing person signs in with their repository's name), and    `POST /repository/delete` sends `identity` beside `repository`. A    credential change answers `{"identity": …}` where it answered    `{"repository": …}`. 3. `substratectl`: `login --identity <name>` and `register --identity    <name>` (`--repository` alone still works and names the person after it);    `user reset <name>` runs with the server up. 4. An archive carries its repository's people from this release on. One    written before it (a manifest without `identities`) still holds the    sign-in record of a release before identities, and the boot makes the    person from it, with the same password and second factor, as it does for    a repository upgraded in place. A repository comes back without a person    only where its copy does not carry them: an export somebody else took    (an export carries the person who took it), a copy whose sign-ins do not    open under this host's key (refused unless the repository is listed, and    then its people are left out), or a person whose sign-in name another    person here holds. The tokens it carried for them are refused until    `substratectl user reset <repository>` (its id where its name is a    person's; `--identity <name>` to pick one of several) gives each back    under the identity their actor names, with a new password and second    factor. A build of `main` from before this one refuses a manifest that    carries `identities`. 5. A function body or app reading `core/credential` finds nothing; `GET    /identity` says whether the person has a second factor.
* **engine:** a record's `propertyMeta` is gone; a read serves `marks`. To upgrade: 1. Stop the server and copy the database (pg_dump) and the whole data    root, its archive included, before the new server starts: SQL migration    0026 replaces the `property_managers` table with `property_marks` and    re-keys `property_offers` by source record, and the history is converted    (each manager effect becomes a `mark` or an `unmark`), so going back is    restoring those copies under the older release. 2. Start the new server. The boot converts every history line and    rebuilds the marks from it: a stored `owner` or `bundle` tier pins, a    `machine` tier does not, and no converted mark has a `derivedFrom`.    A manager row on a value an earlier conversion took out (a package's    `actors`) becomes no mark, and one on a trigger run's `principal` a    mark on `token`, where that value moved. 3. Clients: read `marks.<property>` (`pinned`, `setBy.ref`,    `onBehalfOf.ref`, `derivedFrom[].ref`, `setAt`, and `alternatives[]`    with `derivedFrom.ref`, `value` and `updatedAt`) in place of    `propertyMeta.<property>` (`manager`, `tier`, `alternatives[].actor`).    The records feature is at revision 5. 4. To let sync replace a value, POST    /api/v1/<kind>/<id>/release with `{"properties": [...]}` (or    `substratectl release`) instead of writing null, which a required    property refuses; POST …/pin (`substratectl pin`) keeps the current    value. 5. A function body that read `record.propertyMeta` reads `record.marks`. 6. `substratectl get -o yaml` prints `status.properties` as marks; a    script that read `manager` or `tier` there reads `pinned` and `setBy`.
* **engine:** a repository's history converts to a new changelog dialect at the first boot of this release, and `body` is held to its declaration.
* **vocabulary:** the vocabulary dialect is 6, so a server from before this release refuses a repository this one has opened, and from this release the history of trigger runs and alerts is kept seven days.
* **vocabulary:** a property's `writer:` names types of actor, and the words `owner`, `connector` and `oauth` are refused; the vocabulary dialect is 5, so a server from before this release refuses a repository this one has opened.
* **engine:** a write names its hand by an actor record's id, never by a spelling, and no request names its actor. To upgrade: 1. Stop the server and copy the database (pg_dump) and the whole data    root, its archive included, before the new server starts: the release    before this one refuses a repository this one opened (the vocabulary    dialect is 4 and the history is converted to the next changelog    dialect), so going back is restoring those copies under the older    release. 2. Start the new server. At the boot check it converts every history line    (the spelling becomes the id of an actor record, `principal` becomes    `token`, an app's line gains `onBehalfOf`), and at the first open    repository migration `link_actors` tombstones core's four actor    declarations, clears a package's `actors`, and writes an actor record    for every hand the history names. 3. Clients: a change's `actor` is an actor record id, beside    `onBehalfOf` and `token` (the owner's reads alone); read    GET /api/v1/substrate.reamde.dev/core/actor/<id> for its `type` and    `name`. `actors=` and `excludeActors=` take actor record ids. A history    run carries `token` and `tokenName` in place of `principalName`.    Discovery's `grammar.actors` is `grammar.actorTypes`; an approval    page's `app.actor` is `app.appearsAs`. A property's `manager` and each    alternative's `actor` are actor record ids. A package's `declaredBy`, a    blob's `createdBy` and a call run's `caller` are references to actor    records; a call run's token is `token`. 4. Stop sending X-Substrate-Actor (it is ignored) and drop substratectl's    `--actor` flag from scripts: the command refuses it. 5. A package that ships a document of kind    substrate.reamde.dev/core/actor is refused: drop the document. 6. A function body that read `change.actor` as a spelling reads    `change.actorType` and `change.actorPackage`; a trigger guard that    compared `change.actor` to a spelling compares those instead (the    conversion rewrites a stored guard of the two shapes the shipped    providers used).
* **engine:** a damaged repository no longer stops the server while another repository is whole.
* **engine:** there is no recovery key. Registration answers no key, `recoveryPublicKey` is refused, and a repository moves to another host only with its host key or without its secrets.
* **engine:** the repository directory no longer holds the history, the snapshot command is gone and the export has a new layout. To upgrade: 1. Stop the server. Copy the database (pg_dump) and the whole data root:    that copy is the only way back. 2. Remove SUBSTRATE_DIGEST_BYTES_PER_SECOND and    SUBSTRATE_CHANGELOG_SEGMENT_BYTES from the environment; neither is read.    The archive's pace is SUBSTRATE_ARCHIVE_BYTES_PER_SECOND (default    8388608, 0 for no cap). 3. Choose where the archive goes. With SUBSTRATE_ARCHIVE unset it is    <data root>/archive, on the data root's own disk, which does not survive    losing that disk. To use a bucket, set SUBSTRATE_ARCHIVE=s3://<bucket>/<prefix>    with SUBSTRATE_ARCHIVE_S3_ENDPOINT and _REGION, the credentials in    _ACCESS_KEY_ID and _SECRET_ACCESS_KEY (or AWS_ACCESS_KEY_ID and    AWS_SECRET_ACCESS_KEY), and _PATH_STYLE=true for a store that needs it.    SUBSTRATE_ARCHIVE=off writes none. 4. Start the new binary. Its first boot reads each    <data root>/repositories/<id>/ the old server wrote, holds every line it    holds to the table (a line that differs refuses the boot, naming it),    takes in the lines the table lacks, renames repository.json to    repository.json.adopted, converts the table, and then removes    changelog/, sealed/ and the set-aside manifest, keeping blobs/ and    spool/; a boot cut short anywhere is finished by the next start. Each    repository's first archive pass then copies its whole history at the    pace above. Let it finish before a planned restart: a process stopped in    the middle of a first copy copies the history again from the start.    `substratectl repository inspect <name>` prints how far behind the head    each archive is. 5. Back up the archive and the database from now on. `substratectl    repository snapshot` is gone. A clean stop runs a last archive pass,    bounded at 30 seconds, and logs at error when it does not finish; before    copying the archive, check that `substratectl repository inspect <name>`    says "0 behind the head, 0 blob(s) missing" and no STOPPED line for each    repository, and that `substratectl repository verify <name>`, which    reads the archive back, passes and prints no "NOT VERIFIED" line. To    restore, put the archive in place, start with an empty database and    boot. After restoring the database from a backup beside an archive, with    the server stopped, run `substratectl --dsn … archive resolve <name>    --keep-database` for each repository, which starts a clean archive. A    snapshot or an export taken before this release still restores the old    way: put its directory under <data root>/repositories/ and boot. 6. Know what the archive does not hold against (docs/operations.md, "The    archive's contract"): never point two databases at one archive, which is    not safe; a store that lists stale or partial results, or loses an object    after answering, is not supported, and `repository verify` finds a loss    only when it runs; a write confirmed after the last published manifest is    lost with Postgres's storage; restore the database only with the server    stopped; a directory store on a network mount that hangs blocks in the    kernel; and bytes a late put leaves after a deletion may stay in the    store, unread and counted by `verify`. 7. A script that reads changelog/ or sealed/ under the data root, or that    unpacks an export expecting snapshot.json, reads the archive's layout    instead (docs/stored-format.md): repositories/<id>/manifests/<archive>/    <epoch>-<hash>.json (format 3; the newest archive's highest epoch is the    one to read, and an archive a `deleted` mark of a newer id covers is not),    and the objects the manifest names under repositories/<id>/<archive>/:    changelog/<dialect>/ pieces, sealed/, spool/ and blobs/<digest>.<pass>.    An export is an archive of its own; extract it into the store. Rollback: stop the server and restore the database and data root copied in step 1, with the old binary. An older binary refuses this database (migration 0022) and the archive's manifest format 3.
* **engine:** migration 0021 changes how every record kind and id, and every repository id, sorts. It runs only with no other server running against the database, changes the order of some listings, refuses every list and window cursor taken before it, starts the server's unfinished passes and drains again, and closes the rollback.
* **vocabulary:** a reference may no longer declare a link property named `repository`.
* **api:** `POST /api/v1/catalog/{id}/install` and `POST /api/v1/catalog/{id}/import` are gone, and a catalog entry's and an approval package row's `tier` is now `keptBy`.
* **catalog:** a kind a publisher published is permanent. `substratectl publish --check` refuses a release that declares `movedFrom` on a kind, or that drops a kind any version the authority document lists declared, with `--allow-narrowing` or without it. A server refuses to install a release a publisher's document serves that declares `movedFrom`, whether or not the repository holds the kind it names, or that drops a kind the version the repository holds declares.
* **vocabulary:** the vocabulary dialect is 3, and every repository is stamped with it at its first open under this release.
* **engine:** a schedule trigger that states no `missed` now fires only the newest occurrence it missed (the server off, the trigger disabled, a repository restored to an older fire state), where it fired each one. The new server's first dispatcher pass, seconds after it starts, reads every existing schedule trigger this way, and the release before this one refuses the `missed` key, so a trigger whose every occurrence must run is held disabled across the upgrade. A trigger's missed occurrences are counted from its fire state, which a disabled trigger keeps and an edit never moves.
* **engine:** requests are paced per person, and one refusal is worded per person.
* **api:** a list page and two keyed writes answer differently.
* **engine:** two writes that were admitted are refused.
* **engine:** a repository's storage is keyed by a minted id (`rnd-…`), not by its name. The first boot of this release converts every repository, and an older server cannot open one afterwards.
* **api,engine:** a record's `PUT` and `PATCH` (`/api/v1/{authority}/{package}/{kind}/{id}`) refuse any query parameter with `400 bad_request` naming it; installed code (a function, an agent, a provider's sync) can no longer write a change-request policy by any path; and an app's check plans only the packages its token's scopes name.
* **api:** the discovery file's `stability` value `alpha` is now `experimental`, and the `apps` feature reports `beta`.

### Added

* **api:** add a catalog package through one route, and say who keeps it in keptBy ([04e2f8e](https://github.com/geoah/substrate/commit/04e2f8e31346e742614718ec9be5d04f9c304f74))
* **api:** have the turn a queued message starts say which messages it reads ([8172399](https://github.com/geoah/substrate/commit/8172399b45918166a559119f83a6e4ebf3b8bb0e))
* **api:** keep a queued message out of lastMessage, and start its turn after a restart ([e6da9cc](https://github.com/geoah/substrate/commit/e6da9ccd04943241dbfc95a050466e891e047555))
* **api:** let a chat message name its own id, and continue a thread with no message ([9b8a970](https://github.com/geoah/substrate/commit/9b8a9706f842a87a8230388301c0e0b6110f687a))
* **api:** let a person's view and an app's agents scope reach thread marks, and raise the records feature for me ([793bae0](https://github.com/geoah/substrate/commit/793bae0055cc7fb4461cd64542ac382da4b61f90))
* **api:** let a repository be renamed, its old name resolving for 90 days, and complete a short name under the public host ([691c441](https://github.com/geoah/substrate/commit/691c44101f170d9a4fbec5c2cf80f595d5f71276))
* **api:** narrow a list by the records of another kind that point at each row ([31621b9](https://github.com/geoah/substrate/commit/31621b94379d9b46cebb7911e4d8c1878b30ae25))
* **api:** publish a package of the repository's own under a domain it proves, serve its releases, and keep the project's name permanent ([b69e5d2](https://github.com/geoah/substrate/commit/b69e5d28c9be03420f609477bb4b847737607b99))
* **api:** put stability labels on packages and features, each feature with a revision ([e63a289](https://github.com/geoah/substrate/commit/e63a2898accf320cbc292f63a86703e09f2bc340))
* **api:** retry keys on put, patch and delete, a reason for a write in doubt, one list-again answer ([7054a39](https://github.com/geoah/substrate/commit/7054a396484ed674b00cf861dfef95ac0178c016))
* **api:** say a messageId that names another message is taken, as a reason ([0c87618](https://github.com/geoah/substrate/commit/0c87618489d27beade3c9d49d238451caf5dd5c9))
* **api:** say where streamed text belongs, stream a resumed chat run and keep what a failed call streamed ([e7b0c76](https://github.com/geoah/substrate/commit/e7b0c76d67ed9b5cbd8813d745f4dac3722fd102))
* **api:** settle a run with a cause from a closed set, and answer a provider's failure as unavailable ([6ca92e0](https://github.com/geoah/substrate/commit/6ca92e030377bf605ff34a165738f950d303f3d9))
* **api:** take a message sent while a chat turn runs, and read it at the turn's next call ([6a7c972](https://github.com/geoah/substrate/commit/6a7c972389e5919b13f7a5e35ae616e8da69c521))
* **api:** the tool events and a tool row say when the call ran ([8e3bfa3](https://github.com/geoah/substrate/commit/8e3bfa325841ebf6bdfbe8a86d92e622ce439d6e))
* **apps:** a record named by a bare path or a scheme-less link is its pill, and the record sheet opens in Substrate ([2e40e42](https://github.com/geoah/substrate/commit/2e40e429681ee73a791bed504c31fa4f73c4fb2e))
* **apps:** answer from a notification: reply with text, approve or decline, or pick an option ([b0e942b](https://github.com/geoah/substrate/commit/b0e942bd55ee198ffdfaebe7518507987927a098))
* **apps:** draw a record as one pill in Chat, inside a reply's text as under it ([cea560a](https://github.com/geoah/substrate/commit/cea560a2234cc719e78ba646852ed874eae443d1))
* **apps:** Return makes a new line in Chat's composer and Command-Return sends ([3699908](https://github.com/geoah/substrate/commit/3699908d24d18b5cb131596801f8cf5cbc24ec36))
* **auth:** a sign-in names a person, who picks the repository ([0639e42](https://github.com/geoah/substrate/commit/0639e424cecc0d9e866b8a8eb175898aa5b25060))
* **auth:** roles, one check for every hand that writes, and the list of control kinds ([346359d](https://github.com/geoah/substrate/commit/346359ddcd7706db9e740c6d5e52d51a9ad286a1))
* **auth:** sign out everywhere, and every stream ends with its token ([a4ff767](https://github.com/geoah/substrate/commit/a4ff767796dd1f63a4bfe805cedf1ca61d06830e))
* **catalog:** a publisher may not rename a kind, and code from outside publishers is experimental ([842b96a](https://github.com/geoah/substrate/commit/842b96aa5634b20c858f7b0785ce18a700f7d95c))
* **chat:** a call to another assistant is a panel of its own, with what it was asked, its clock, its answer and what it changed ([f7d4e58](https://github.com/geoah/substrate/commit/f7d4e5896fe4b6ad2675dab5a7f00ffb0ce31e8d))
* **chat:** a diagnostics file a person can share, of decisions and timings and never a word ([0f300f1](https://github.com/geoah/substrate/commit/0f300f1f80ba577ed963979e851b8b560379b7d2))
* **chat:** a light tap for Stop, and for a reply that lands while its person is elsewhere in the app ([c8277f3](https://github.com/geoah/substrate/commit/c8277f37308dba92f8550e4f0d1733a820528396))
* **chat:** a seam to flush the composer's field before the draft is sent from outside it ([2aee437](https://github.com/geoah/substrate/commit/2aee437ab62cec56b392eecfb4c29654c37b28ef))
* **chat:** answer in words by a message that names the question, and say whose hand ended a card ([71bf86a](https://github.com/geoah/substrate/commit/71bf86aeea6be4e8b76f17ac7c8ff4369da74027))
* **chat:** ask the server's document for the continue route, and follow the settled causes and codes ([524d6dc](https://github.com/geoah/substrate/commit/524d6dcf29e2cb27ec3850eb24caf3193c09df95))
* **chat:** choose a new chat's assistant from its title, not inside the field ([5b56b0f](https://github.com/geoah/substrate/commit/5b56b0ff3535d7fd26b87d0bcd278beede708ecc))
* **chat:** close a reply's unfinished Markdown for display while it is written ([65fedff](https://github.com/geoah/substrate/commit/65fedff83bff825b5178faf366068177feaf6984))
* **chat:** colour a reply's code by its fence's language, a line at a time ([76ab025](https://github.com/geoah/substrate/commit/76ab025d7475cd55e3620c790b15e40bbe1df9b2))
* **chat:** draw code in its colours, tables for their room, and a row of actions under the last reply ([ca0d961](https://github.com/geoah/substrate/commit/ca0d9611b9bc6a036b4fa899ca099e1975187ca5))
* **chat:** draw each failure place for the gallery, say the server by its role, and write the design ([3250d40](https://github.com/geoah/substrate/commit/3250d40790183895a450f78d11ac5e8d92c56c63))
* **chat:** draw only what changed while a reply streams and while typing ([41e8cd5](https://github.com/geoah/substrate/commit/41e8cd57eaf36ecd8334e821dda872911869a8da))
* **chat:** draw the diagnostics page apart from its sheet, with a picture of it ([9964453](https://github.com/geoah/substrate/commit/9964453ec79ce7a229c66fc59240b69b2593d2ab))
* **chat:** fold a turn's rows and its stream into one model ([d71cee9](https://github.com/geoah/substrate/commit/d71cee92ae8c98e4647baeccab16651f7744ccb0))
* **chat:** follow the reader, show the thinking in a window and say what a reply is doing ([7fe41d9](https://github.com/geoah/substrate/commit/7fe41d99e1e4fec2ff6cdd43957f61c47c0b7d93))
* **chat:** grow the list and a transcript past their first read, pin and archive chats, search the server's messages and open to a chat ([cd6d20c](https://github.com/geoah/substrate/commit/cd6d20ccadcae7cc41435d8089f5c80d56f0710b))
* **chat:** grow with the text size, give every control a whole target and never clip ([a14a5fd](https://github.com/geoah/substrate/commit/a14a5fd128510a0c099f01144762efc2b385acd4))
* **chat:** hold the microphone to talk and let go to send, a microphone in the chat list, and Settings say what tap and hold do ([40d87fd](https://github.com/geoah/substrate/commit/40d87fd5df56b8158c610f169db0dccd39e41350))
* **chat:** keep a failure as a value until it is drawn, in one place, with one button ([6b1e2ed](https://github.com/geoah/substrate/commit/6b1e2edb0b47287cc43a77a9478581989bc8c89d))
* **chat:** keep how far a person has read in the server's marks, so a chat read on one device is read on every other ([294cba0](https://github.com/geoah/substrate/commit/294cba0e40f7af93de3e58af951899b11c29a4f3))
* **chat:** keep the transcript to a reading measure, and give tables and code the window's room ([48a05b5](https://github.com/geoah/substrate/commit/48a05b52e9fde1d976bf2306ec7036c5dbefe8ec))
* **chat:** notify once for a turn that ends on a card, by one predicate, and end an archive when its person answers ([204b4f4](https://github.com/geoah/substrate/commit/204b4f4cd53fbaa809c30bf549ff3e924f66a150))
* **chat:** open a chat at its New line where that stands above the rows held ([d397e10](https://github.com/geoah/substrate/commit/d397e10274735d141ba08ad2a0fd126c74ddc258))
* **chat:** parse a reply in the presenter, as rows that hold still ([474d333](https://github.com/geoah/substrate/commit/474d333b3ce7351578c36fc55c12d4078446ebe1))
* **chat:** say how a card ended once, on the call that asked ([f8228b4](https://github.com/geoah/substrate/commit/f8228b4eb5b2a1956c07c3469748b40f4d746266))
* **chat:** say how a table is laid out for its room, and when code offers to wrap ([7e0cb66](https://github.com/geoah/substrate/commit/7e0cb668fda3bf20528dc7e623bc888631a874ae))
* **chat:** say what stands under the last reply, and offer the run again in one place ([cfdad11](https://github.com/geoah/substrate/commit/cfdad11d91242095c5228405d9353e49ffae57ee))
* **chat:** send every message under an id of its own, and send one whose answer was lost again ([2e58280](https://github.com/geoah/substrate/commit/2e5828049c528410e0ac12cd224888062df871aa))
* **chat:** send while the assistant works, fold a resolved card into its call, and answer a question in your own words ([ceef5b4](https://github.com/geoah/substrate/commit/ceef5b4c93521af8d5475435be06c1bae988d179))
* **console:** answer a question in your own words, and say whose hand resolved a card ([e0ccff1](https://github.com/geoah/substrate/commit/e0ccff1cf4d0e9641d2f00227694a655b091bb37))
* **console:** keep a reply in place across an attach, stream a resumed run and offer Continue on a cut reply ([3de67d8](https://github.com/geoah/substrate/commit/3de67d8079f1ab03590d5e53652a72d71c2ac679))
* **console:** pin and archive chats, with a pinned section, an Archived view and Undo ([a0f0c1c](https://github.com/geoah/substrate/commit/a0f0c1cfd761e8f6f80e603d6f04f5074bd31073))
* **console:** say a failed turn in one sentence with one button, by its cause ([d33c3a4](https://github.com/geoah/substrate/commit/d33c3a45b912725ac51a7bbc652a31c5a58f9e6a))
* **console:** send a message while the assistant works, and show it queued until it is read ([7731263](https://github.com/geoah/substrate/commit/773126365dc4c76cd4f55a0b58fd257986d059c5))
* **console:** send each chat message under its own id, and continue a thread without a message ([6053a31](https://github.com/geoah/substrate/commit/6053a3131729dc5652a06667d80e70c4e86a3218))
* **console:** show which chats are unread, move the mark after reading and offer Mark as unread ([9c36663](https://github.com/geoah/substrate/commit/9c366639054036693f6f64a50cc97d198cc9e002))
* **console:** write agent prices, costs, caps and allowances as US dollars ([03c9e65](https://github.com/geoah/substrate/commit/03c9e651af4fb5dca5c87387100c86a2fb40844a))
* **engine:** a chat message names the question it answers, and a resolved card links the hand that resolved it ([5a8ce3b](https://github.com/geoah/substrate/commit/5a8ce3b6173a67c13b17d50fc34f891616c2a9cd))
* **engine:** a property's mark says whether sync may replace it, apart from where its value came from ([c5b4e80](https://github.com/geoah/substrate/commit/c5b4e80ae010e1d9bfbaa1be26657c7cd0b525a1))
* **engine:** a schedule trigger runs only the latest of the runs it missed ([77d23ae](https://github.com/geoah/substrate/commit/77d23ae53a7e3b753eabb17ab32b7525841c28da))
* **engine:** compact a record's history into a state entry, and replay its version and times from it ([494e358](https://github.com/geoah/substrate/commit/494e3589b20d93545442f9d3230c8a734ade9a5e))
* **engine:** compact a shipped record like any other, and keep its deletion's line instead of forgetting it ([e1f9121](https://github.com/geoah/substrate/commit/e1f912171a4a8ade7a44deb5768faabfd803c202))
* **engine:** compact what is past each kind's retention in a paced pass, and forget old deletions where a deployment asks ([bc0e3b4](https://github.com/geoah/substrate/commit/bc0e3b41139fe03daa3d041c70969b1f4890abac))
* **engine:** compact what is past each kind's retention in a paced pass, and forget old deletions where a deployment asks ([3e254a7](https://github.com/geoah/substrate/commit/3e254a795b2606af18572a8b0dd4977418424521))
* **engine:** confirm a write in Postgres alone and copy each repository to an archive after the commit ([6062b8d](https://github.com/geoah/substrate/commit/6062b8db9c14b8cbddc7d60385534d70432e97df))
* **engine:** document the stored format, keep v0.123.1's directory and add the conversion chain ([aa791fb](https://github.com/geoah/substrate/commit/aa791fba20f76844e21ae2d87801b6741ab588db))
* **engine:** erase a record's history on a permanent delete, and give a record a forget door ([2409bbd](https://github.com/geoah/substrate/commit/2409bbdc09622c6b4d2dc51801087a037d7cdbb6))
* **engine:** every hand that writes is an actor record, and a write links three of them ([ba29ba9](https://github.com/geoah/substrate/commit/ba29ba97c02bca6f6cd197fb8170f41c95bf64e3))
* **engine:** hold a pin and a release of a thread mark to its person, and resolve `me` for a run that acts for one ([4895ecc](https://github.com/geoah/substrate/commit/4895ecc0dcf93acb7fb116fd5def402cc64817ae))
* **engine:** keep a repository's own kinds in the local namespace ~, with its name another spelling of it ([7ddae89](https://github.com/geoah/substrate/commit/7ddae89a2567bb93ae9386644cf09d83db88626a))
* **engine:** keep every deletion by default, so the compaction pass forgets no record's history unless a deployment asks ([#1493](https://github.com/geoah/substrate/issues/1493)) ([73d3eb0](https://github.com/geoah/substrate/commit/73d3eb0ec6bbfb54373cde3f60530843b6361a89))
* **engine:** keep how far a person has read a thread as a mark of their own, and the newest message and what waits on the thread ([d230035](https://github.com/geoah/substrate/commit/d2300358d23dd7a5b05376bb7ef40a1a3c6197f1))
* **engine:** key every repository by a minted id, and give existing ones theirs at boot ([7da04d5](https://github.com/geoah/substrate/commit/7da04d517fb2978b6153c1a26a0fb54e0f6ac95f))
* **engine:** let an owner override an agent's budgets and the operator set each repository's allowance ([03c9e65](https://github.com/geoah/substrate/commit/03c9e651af4fb5dca5c87387100c86a2fb40844a))
* **engine:** log each SQL migration a start applies, and a start with none pending ([ee200e8](https://github.com/geoah/substrate/commit/ee200e874dc21c834c6123b690230566d834b22a))
* **engine:** make body an ordinary property, stored and checked like any other ([6cfc5c9](https://github.com/geoah/substrate/commit/6cfc5c92e2e0b42566961ae23f233eb009ae12da))
* **engine:** one reader per repository for its watchers, a token cache, and limits per person ([a6a2028](https://github.com/geoah/substrate/commit/a6a2028b2d93c82084793b5648f2a88aad4ecc4f))
* **engine:** remove the recovery key, and restore a repository without its secrets when the operator lists it ([63bd04e](https://github.com/geoah/substrate/commit/63bd04e9fdbd18046ae39bd506f0488f9875b595))
* **engine:** retry a temporary delivery failure over minutes ([69ba17b](https://github.com/geoah/substrate/commit/69ba17b71135e0cb953f4eceb56f8a7f6c396baa))
* **engine:** set a damaged repository aside at start-up and serve the others ([7658b08](https://github.com/geoah/substrate/commit/7658b0884e13082370ecf6680906917149a8a9aa))
* **engine:** set aside a repository whose first open fails, like one the start sets aside ([d867d2d](https://github.com/geoah/substrate/commit/d867d2d4e4341e3632af12b6d4c44da9ec7dd841)), closes [#1377](https://github.com/geoah/substrate/issues/1377)
* **engine:** title a thread mark by its person and its thread ([b3519cd](https://github.com/geoah/substrate/commit/b3519cdcc43b89d34de7179a09faad8be7d48c47))
* **kinds:** keep a trigger's own history seven days, as other bookkeeping ([904fa99](https://github.com/geoah/substrate/commit/904fa992f32ab567a33e9b4a9aae399ab4c9f366))
* **kit:** a keyed list of rows that hash is hashable ([ee31f39](https://github.com/geoah/substrate/commit/ee31f3981e3d8df2be075e1f21686b03560270f5))
* **kit:** a meter that counts and times the loop, written as signposts ([10c338e](https://github.com/geoah/substrate/commit/10c338ea28a622b9a502f7028082218731ee17c8))
* **kit:** a shape that gives a small control a whole target to touch ([a642530](https://github.com/geoah/substrate/commit/a6425300095c61ff3acecbbc906809c38abdca18))
* **kit:** fill a prominent button with a colour white reads on, and give the spacing scale one unit ([76ee205](https://github.com/geoah/substrate/commit/76ee205b4b58eea11334c957822540ac102119e8))
* **kit:** keep a meter's figures for a few points while no measurement is on ([1be4aa9](https://github.com/geoah/substrate/commit/1be4aa9c15ff8970e311d528b0852e430fa0887d))
* **kit:** publish a presentation in parts, one observable value per path ([f7e0555](https://github.com/geoah/substrate/commit/f7e05558e011e30c997a200e92ad6191da2b855e))
* **llm:** let a person pin and archive a thread on their own mark ([43e508d](https://github.com/geoah/substrate/commit/43e508d0621dc529fec820fc81cbce22cd2dfe82))
* **push:** Substrate Chat registers with its publisher's push relay ([#1513](https://github.com/geoah/substrate/issues/1513)) ([e1e8d72](https://github.com/geoah/substrate/commit/e1e8d72c427c4882b743363360288c1a3b1a11aa))
* **push:** Substrate Chat's notification service extension ([#1515](https://github.com/geoah/substrate/issues/1515)) ([d666feb](https://github.com/geoah/substrate/commit/d666feb6075458e74094e81867fed2eb541e56b3))
* **push:** the push relay, its wire and its image ([#1512](https://github.com/geoah/substrate/issues/1512)) ([6c9f85e](https://github.com/geoah/substrate/commit/6c9f85e0d7f6288d0c6cb88ea285d4138d5bca33))
* **push:** the server half and the core/device kind ([#1514](https://github.com/geoah/substrate/issues/1514)) ([9e1526a](https://github.com/geoah/substrate/commit/9e1526aeef82b8167d7e7c342aba3e873b5436e3))
* **tasks:** a task names its origin and people, and a list can be finished (tasks package version 3) ([#1500](https://github.com/geoah/substrate/issues/1500)) ([263861f](https://github.com/geoah/substrate/commit/263861f806b9e499c74b641f368ffceb53e062f3))
* **today:** Substrate Today, one pane for the day, with the routines and today packages ([#1521](https://github.com/geoah/substrate/issues/1521)) ([7e8cad2](https://github.com/geoah/substrate/commit/7e8cad25a3ccf5621ce1be36028a88a1705e5332))
* **vocabulary:** a new declaration key raises the dialect, and a package states the one it needs ([c10b9a2](https://github.com/geoah/substrate/commit/c10b9a2a381bd7a014f1184836f13b401eb8f4e8))
* **vocabulary:** a package names the function interface its code is written against ([225222b](https://github.com/geoah/substrate/commit/225222b9a6a48179755cab02ba747af128fd215a))
* **vocabulary:** a property's writer names types of actor, and its three old words are refused ([c8d778a](https://github.com/geoah/substrate/commit/c8d778abfe2131d894584110fd5621b4383a2503))
* **vocabulary:** let a kind declare how long its history is kept, and a repository override it ([a488bf1](https://github.com/geoah/substrate/commit/a488bf181e60a99298b208804ca8c5111bc5793b))
* **vocabulary:** let a kind declare how long its history is kept, and a repository override it ([03fbaca](https://github.com/geoah/substrate/commit/03fbaca0adacb25727f6f3b6bc68b240cd2a9b2f))
* **vocabulary:** reserve `repository` as a key of a reference value ([c0d2247](https://github.com/geoah/substrate/commit/c0d2247a83c97d4ef6ccb580581252442b281bb2))


### Fixed

* **api,engine:** refuse a query parameter on a record PUT or PATCH, restore the checks on a shipped kind move, keep vectors through a rebuild, keep functions off policies, and refresh only packages an app's token names ([1c10654](https://github.com/geoah/substrate/commit/1c106546da0ed22e6cd4080936d7c31579fea0f0))
* **api:** carry me in a filter at records revision 8, since main took 7 for forget ([74469d2](https://github.com/geoah/substrate/commit/74469d29fb7a67fdd92702dcc4239cd2dd758f56))
* **api:** hold a referencedBy arm on a person's list of kind declarations ([dfb65be](https://github.com/geoah/substrate/commit/dfb65befee88d90ab849be9f790cc6d22c83ba4b))
* **api:** say nothing about a message a hand may not reach, and send an unanswered message again as it was sent ([bb2147c](https://github.com/geoah/substrate/commit/bb2147ce03526b0d6ffe9d7d31e367ca5785f6fb))
* **api:** sort spend limits as billing, keep a key refused inside a stream, and keep the database's address out of a run's words ([509f201](https://github.com/geoah/substrate/commit/509f20110e4f83758e15fda8eff6fb6f26011ec3))
* **apps:** a record path in a link's label or a longer code span stays as written, and a hold let go while listening starts never leaves the microphone on ([584cb12](https://github.com/geoah/substrate/commit/584cb12da4c3fc2dae5ba487846d042e0cec7118))
* **apps:** answer a notification's background action on the main thread ([2113925](https://github.com/geoah/substrate/commit/2113925a5e7e0a2e14ac2c39a4f4d351322201c5))
* **apps:** compile the iPhone's install from the feed into the feed's release alone, so an App Store build holds no itms-services ([3c6e163](https://github.com/geoah/substrate/commit/3c6e163b2184d2e0598f73371d45fb5e56bb9e3d))
* **apps:** draw Chat's selected row, grey labels and toned words in colours that read on their fill ([2da756a](https://github.com/geoah/substrate/commit/2da756a191f9246fef3b15444f1352adbebded57))
* **apps:** fetch every published closure of a package before checking a new version of it ([97042c6](https://github.com/geoah/substrate/commit/97042c6b1bed9be7c765d6d3eb430f7bd2e90470))
* **apps:** fill Chat's own prominent buttons with the accent as a fill, and hold the tests to what they claim ([a4e045f](https://github.com/geoah/substrate/commit/a4e045fab5a1db75461d08885b79edd38bcccaa6))
* **apps:** keep the cursor inside the draft when Return follows a carriage return ([53a5f0e](https://github.com/geoah/substrate/commit/53a5f0efc0c19cf7fb1dfdef819aaa8c532ccf5c))
* **apps:** make the whole pill in a line the link, dim a gone one, and keep two of one record apart ([9d38a6f](https://github.com/geoah/substrate/commit/9d38a6f6119c50092b2d275bf0713862c74bc583))
* **build:** move to Go 1.27.4 for the net/http advisory ([3b6f8da](https://github.com/geoah/substrate/commit/3b6f8da023a6d28f560f5b7bca9db0759e7838bb))
* **chat:** a broken stream is reconnected to and never called a failed run, and every failure the owner can act on has its way on ([bccff96](https://github.com/geoah/substrate/commit/bccff96507ef93c187e802e52580fab870c49013))
* **chat:** a chat whose agent is gone offers a new chat, and a passing provider failure is continued on its own ([d04af80](https://github.com/geoah/substrate/commit/d04af80bb1d30584c9bc729a948403d5a359d707))
* **chat:** a continued run's first call is not the reply before its ([c3a58ab](https://github.com/geoah/substrate/commit/c3a58ab266e0f444ee993ee22b94cc7cb127e5e1))
* **chat:** a heading written straight above a helper's first paragraph leaves the paragraph in its panel's line ([6321843](https://github.com/geoah/substrate/commit/63218431ed0e5b48ade60d4ddd57c3640362de36))
* **chat:** a lost Continue answer leaves the thread's own failure, and a stream wait that closes quietly stays quiet ([59f596b](https://github.com/geoah/substrate/commit/59f596b471eec105eeb31a2ebb9791deb1031910))
* **chat:** a wheel turned a little at a time is the reader's until it rests ([ff4903d](https://github.com/geoah/substrate/commit/ff4903db14bc7919b5344786f4a98fe5a2a8d045))
* **chat:** answer or dismiss a question drawn from the pending list before its own read lands ([2b9f3d5](https://github.com/geoah/substrate/commit/2b9f3d5370f3f2e95451192d208cd178cc08fdba))
* **chat:** ask for no continued processing while a reply streams ([fc7f347](https://github.com/geoah/substrate/commit/fc7f3476cabad8fb1dd8f8f358715483eec8cf92))
* **chat:** ask whose hand ended a card again where no read was answered ([9cd0a4f](https://github.com/geoah/substrate/commit/9cd0a4ffe37e4d9685d2fc9d4f22fa8a1613ed08))
* **chat:** call a message queued only while a stream is open to say otherwise ([7be3264](https://github.com/geoah/substrate/commit/7be3264f4d288dca1d68e7b2d957414be0ec57c8))
* **chat:** close what runs over lines where it closes, in a template, a here-document and a tag ([54c478c](https://github.com/geoah/substrate/commit/54c478ce8aaed091a3c8d3e480c5ef94e5af7e23))
* **chat:** date and order a chat by its last turn, not its row's last write ([#1510](https://github.com/geoah/substrate/issues/1510)) ([3bbe34c](https://github.com/geoah/substrate/commit/3bbe34c8dad3a91e276e10350d3b6a2fa2e9261b))
* **chat:** draw a line's record pills only where the line holds one ([3ecbe7e](https://github.com/geoah/substrate/commit/3ecbe7e915410cb2a7c9e822cf22340662a69a07))
* **chat:** end a chat's archive on any read's word while the read beside a message is out ([56e24f2](https://github.com/geoah/substrate/commit/56e24f2623ccbf7f6cdbb3825b80343a3def3343))
* **chat:** fix the four defects the seeded runs knew of, and keep every row of the feed ([1aaf942](https://github.com/geoah/substrate/commit/1aaf942a5b314167e73de1ad62a4869dd29b9eb3))
* **chat:** forget what a stream let go said was queued, a send into a running turn's too ([b01932c](https://github.com/geoah/substrate/commit/b01932c36cd8bcac468500d5dcb17da57680bbc9))
* **chat:** give a failed turn's card a row of its own ([4846e45](https://github.com/geoah/substrate/commit/4846e452a5d8d4657bc18749007656d4f12809b8))
* **chat:** give an unsent message back through the rewrite the field takes ([a9b3084](https://github.com/geoah/substrate/commit/a9b3084e294350dd8cbaa5868dc665a2813b8ba9))
* **chat:** go to a transcript's end by its true last row, and let a row that leaves take only its own word ([7342549](https://github.com/geoah/substrate/commit/7342549bb13ccc2a74eba2e3f592bc8f88bcfcdf))
* **chat:** keep a finished paragraph as written behind a line that waits, and start a table under a heading ([9ad4fac](https://github.com/geoah/substrate/commit/9ad4facf7b38ab7d507394792b32e20973e88651))
* **chat:** keep a notification reply's text before the device is told its action is over ([ebc9f18](https://github.com/geoah/substrate/commit/ebc9f18b08974f3337b4690f4b0438719361931d))
* **chat:** keep a reader at the row they had when rows arrive above ([0d25df8](https://github.com/geoah/substrate/commit/0d25df80f39295a97ff46e1ba71c192b28f4be4a))
* **chat:** keep a reader's line when rows arrive above, and read the rows before only for a reader at the top ([903d1c0](https://github.com/geoah/substrate/commit/903d1c06a221ac1387c29bec66641c57056a9043))
* **chat:** keep a row as tall as the room by the row under it, and let a row that leaves the screen take its place with it ([1dfcff7](https://github.com/geoah/substrate/commit/1dfcff75098b21de0bedacf9d0b3791e1ae606b0))
* **chat:** keep a transcript lazy where it has rows to ask for, and make one laid out whole lazy again once it is long ([01544c9](https://github.com/geoah/substrate/commit/01544c9dab58fc1da5ef281c76fa2ca4a6519207))
* **chat:** keep a waiting card's notification through a read and a stale row, and an archive made after its person spoke ([d14de0b](https://github.com/geoah/substrate/commit/d14de0bdafb6c43ea1150ccfffe64607f0510e4c))
* **chat:** keep a watch refused twice as compacted as the list's failure ([a3e2fb3](https://github.com/geoah/substrate/commit/a3e2fb35ab0b53c9785c86b32663daef9a72f631))
* **chat:** keep the composer's field through the picker going, and read a call written over several lines ([87cc077](https://github.com/geoah/substrate/commit/87cc0778fadbd3cfed7d1df5efd4aa526e8aa901))
* **chat:** keep the lines over the composer whole at the largest text size ([23d47e0](https://github.com/geoah/substrate/commit/23d47e0f0fb5f50ba576973d0f06782cf26b8048))
* **chat:** keep the notification of an archived chat that came to wait, and drop an archived page cut under another filter ([1e0b7f6](https://github.com/geoah/substrate/commit/1e0b7f6ebd45b59e31883ed30653169101ac0dbe))
* **chat:** keep the row under the last reply right while a run goes on, a card waits or a message is queued ([ce8fe51](https://github.com/geoah/substrate/commit/ce8fe51a1a890747333fa95af67e651ac65de611))
* **chat:** keep the same words typed again, tell the list of a missing route once, and say a refused continue ([879c085](https://github.com/geoah/substrate/commit/879c085dc5eb9f47333508e9a88d4b3992a51fd7))
* **chat:** keep what a cut-off run drew through the next send ([1e240ca](https://github.com/geoah/substrate/commit/1e240ca3950715fbb952afcf6e6930de5c2c2251))
* **chat:** leave a reader who has moved where they are when the "New" line comes late ([c75d22f](https://github.com/geoah/substrate/commit/c75d22fe55f38261e722b827f169104f532ae6cc))
* **chat:** let the parser say where a reply being written ends, and hold its parses to 30 a second ([a3e2c0c](https://github.com/geoah/substrate/commit/a3e2c0cde0230a99c32d012580f10fbe6639b47a))
* **chat:** list the failure fields in what each presenter part reads ([98b4d7c](https://github.com/geoah/substrate/commit/98b4d7c3b51573465f05f2094689b9f2789765b5))
* **chat:** make an unnumbered stream's turns anew when it is joined again ([d570c70](https://github.com/geoah/substrate/commit/d570c70dfc2d6aea073670902ef18c7dba29591f))
* **chat:** never read a lazy stack's second guess at its heights as the reader scrolling up ([e0e5647](https://github.com/geoah/substrate/commit/e0e56479cb9d4f00044b3ca71ce66eb55ade5a28))
* **chat:** never take a message out of both files after a failed write, say when the folder never opened, and give a field that keeps its own text what the composer was given ([694cf30](https://github.com/geoah/substrate/commit/694cf301809ffb60322620e2f2aa166ae8f2a0f2))
* **chat:** no sign-in page at launch, a chat being sent to lists as Working, and marks from other devices are read on return ([ce03c09](https://github.com/geoah/substrate/commit/ce03c09716a249ac469721bb3ba3a11aab696cfe))
* **chat:** note a feed row only into the history it was said in, bound a large batch of diagnostics, and hold the file to its own vocabulary ([6d5243e](https://github.com/geoah/substrate/commit/6d5243e575ab1cfd7c11277372890c78573b4c4a))
* **chat:** offer Try Again under the person's message where a run ended before any reply, and draw a table with no row yet as a card ([846b92b](https://github.com/geoah/substrate/commit/846b92bc4b8cbe8b5d318abaec57528e4c57439f))
* **chat:** open a chat with its rows on screen at every text size, laid out whole where it is short ([06f8951](https://github.com/geoah/substrate/commit/06f8951021ce68bf7aa01f29097f84d138ec790e))
* **chat:** open a found message that lies above the rows held, and show a running row's spinner on the selected row ([62939c0](https://github.com/geoah/substrate/commit/62939c0eacb4a833379121f4bc700120d3bf9d75))
* **chat:** put a chat opened on older rows at its "New" line once the rows that bring it are laid out ([49a4cb8](https://github.com/geoah/substrate/commit/49a4cb8ca0e51c3b6f1c1d9caba8b5f8be63e90c))
* **chat:** put right a transcript a wheel left past its end ([fabe31b](https://github.com/geoah/substrate/commit/fabe31b42e8a979dcf17a90e715bb530a80218b2))
* **chat:** read a chat's rows once where it is shown before its row is held ([ed0cda9](https://github.com/geoah/substrate/commit/ed0cda9e916ee4928bf6e1adaa9a0cdf78fa90f4))
* **chat:** read a row that is behind its mark by a read of its own, so an older list read brings no dot back ([2d5111a](https://github.com/geoah/substrate/commit/2d5111ae3c1c5b2cca16ffde62ee3cc62f2b7726))
* **chat:** read every link of a line as its own words on a Mac ([4c9d0bc](https://github.com/geoah/substrate/commit/4c9d0bc893d2f07728ec86e0222debfec1b2fdfc))
* **chat:** read no chat under the sign-in-ended screen, bring no dot back while a row is behind its mark, and take back what was notified once its mark reads it ([59ca633](https://github.com/geoah/substrate/commit/59ca6335923988abb46f13a5227e51ae248e3139))
* **chat:** read the mark beside every message sent, and draw a message that stands unsent last ([64db652](https://github.com/geoah/substrate/commit/64db6520a98933e2392280699aa711502e0a71a8))
* **chat:** say when a message being sent is not saved on this device, keep both drafts of a thread a new chat turns out to be, and read the server's reason for an id that is taken ([bbc75ed](https://github.com/geoah/substrate/commit/bbc75ed8dec850f7bd24824e6d44a68007ba1a85))
* **chat:** scroll the lines over the composer where the keyboard leaves them no room ([a555d6b](https://github.com/geoah/substrate/commit/a555d6b517d07e962b3256502aec0d9c5940d77d))
* **chat:** send a demo's message once its chat can send ([9f024c1](https://github.com/geoah/substrate/commit/9f024c17bb617a8b614d4af7a4ca5b188eeb791a))
* **chat:** send a demo's run to the chat it showed, not the one the window landed on ([f66b66f](https://github.com/geoah/substrate/commit/f66b66fd3a317fc1b01c04828368c238511c428a))
* **chat:** send a reply from a notification behind an earlier one into its chat that still waits ([2202259](https://github.com/geoah/substrate/commit/2202259ba9277782b898eac6b0ae1eba8ad7e543))
* **chat:** Send Again says what the field holds before it sends ([a86c3c0](https://github.com/geoah/substrate/commit/a86c3c008d671053f5af0bf4989dace114a6b709))
* **chat:** send two replies from notifications into one chat one after the other ([c4b3db2](https://github.com/geoah/substrate/commit/c4b3db2e0229f8810d3b6ca999d5f9cf5ff72a1b))
* **chat:** send what the field shows, keep text typed over a sent draft, and write drafts at once on leaving the front ([c259206](https://github.com/geoah/substrate/commit/c259206cc330ff8d56813c0c39938c77b95d3990))
* **chat:** show an assistant's description, and a background agent's reference, whole in Settings ([313f9f3](https://github.com/geoah/substrate/commit/313f9f33d9f68dc4780f4fe86b9a42b3169c490d))
* **chat:** stack a row's two sides by the text size, wrap a fact between words, and keep the composer's field wide beside two buttons ([b30b240](https://github.com/geoah/substrate/commit/b30b24099833eb8cd332bd54d97f7acf9edc6a2a))
* **chat:** take back an archived chat's notification by its mark, keep a flag from a server without them, and leave a reader who moved on where they are ([4676228](https://github.com/geoah/substrate/commit/46762282f73f438b12152cd58feb57f9ec3e3f97))
* **chat:** tell a trackpad's fingers from its glide, and let a send or a jump take the transcript ([528ce7d](https://github.com/geoah/substrate/commit/528ce7dbb50e4876895320113547c6c6076222f0))
* **chat:** wait for a chat's row before a reply from a notification is sent, and keep what says it failed ([5af5ef8](https://github.com/geoah/substrate/commit/5af5ef83f3a5fbe693c956af4c8bc1579588a254))
* **chat:** write drafts at once from the first word of leaving, in the order they were asked ([d09133c](https://github.com/geoah/substrate/commit/d09133c41a8d800904530f168874917af752cb6b))
* **console:** never leave a chat that waits out of the list, and reach every archived chat ([eae4914](https://github.com/geoah/substrate/commit/eae49145cb8b00338736a4756e24f90a1ef2c5be))
* **console:** offer an answer in words only once the server has said it takes one, and conclude nothing from a cut page ([d3be25d](https://github.com/geoah/substrate/commit/d3be25dfdb359eb319e40e1f48fe9f64dc0b75b7))
* **console:** open the chats' watches after the lists answer, and keep a chat's part when its mark is not read ([21a441f](https://github.com/geoah/substrate/commit/21a441f2f3b5efdc37311fb92c51ee07574e7cb5))
* **console:** say History shows the changes the repository still holds, not that nothing is lost ([e593f07](https://github.com/geoah/substrate/commit/e593f075fe089dc2ff4a316fd5b78aa9838e20d9)), closes [#1427](https://github.com/geoah/substrate/issues/1427)
* **engine:** a conversion rebuilds the fold only where a line changed or a step says so ([cf3e7e4](https://github.com/geoah/substrate/commit/cf3e7e4184e73675653962b07aa8598dd0cc7291))
* **engine:** a database has one writer process, and a server that takes its lease back refuses for good when another process started meanwhile ([2f672ab](https://github.com/geoah/substrate/commit/2f672abfa76f68af0a857dbbad2c01223c603b39))
* **engine:** a read-only open never raises a repository's declaration format, and writes nothing else ([8c3de49](https://github.com/geoah/substrate/commit/8c3de495c2df7040b3c18d93c9d6477f1db46959))
* **engine:** a rebuild after an erasure is refused no more for a duplicate former id or a merge line left with no resync ([74c93ce](https://github.com/geoah/substrate/commit/74c93ceacff4192553c76045abb439732aeb3b48))
* **engine:** a replay leaves a record's refs rows standing when a write derives the same ones ([#1482](https://github.com/geoah/substrate/issues/1482)) ([869cfbc](https://github.com/geoah/substrate/commit/869cfbc740fd9fe5f60b68d714419645f9fc4fa1))
* **engine:** a replay of a history costs the same at its last line as at its first ([6cb5ae0](https://github.com/geoah/substrate/commit/6cb5ae03af8a3efb719871c957d95b7e94c822e6))
* **engine:** a replay syncs a record's refs rows by key, writing only the ones a write changes ([#1484](https://github.com/geoah/substrate/issues/1484)) ([781a433](https://github.com/geoah/substrate/commit/781a433ddbc82a36ea43eaa9862248c0b5719cfd))
* **engine:** a replay writes each trigger's cursor, schedule and page rows once, at its end ([#1483](https://github.com/geoah/substrate/issues/1483)) ([d407f10](https://github.com/geoah/substrate/commit/d407f102fea480dda7c0536a80051780a069330a))
* **engine:** a restore runs only the repository migrations its archive had not run ([dd3547b](https://github.com/geoah/substrate/commit/dd3547ba70bfe5c55fefd83717109445d01d0ff6)), closes [#1362](https://github.com/geoah/substrate/issues/1362)
* **engine:** a row that does not verify no longer stops the archive once its piece is written again ([33df575](https://github.com/geoah/substrate/commit/33df575d3374b70a05ab3ff8395298b7409db533))
* **engine:** a sub-agent that did not finish says why, and Moss says what it is about to do ([79a8240](https://github.com/geoah/substrate/commit/79a8240d4a3c958104893fa7a688ff7c5a1ecf7d))
* **engine:** a verify beside a server that archives reads the archive again when a pass overtakes it ([fb8d123](https://github.com/geoah/substrate/commit/fb8d123ec9f19648c250832c6fc61e5bc0bb571e))
* **engine:** an agent's declaration no longer waits on an archive pass paused for that agent ([#1517](https://github.com/geoah/substrate/issues/1517)) ([3037e2a](https://github.com/geoah/substrate/commit/3037e2a05e0903e5d7fbbc9b7cd5ff2871c5199f))
* **engine:** an import's refold folds only the declarations in its first pass ([#1470](https://github.com/geoah/substrate/issues/1470)) ([8cecde8](https://github.com/geoah/substrate/commit/8cecde85896af4be3ae4129043fc5e0f4fe0ed8f))
* **engine:** class the turn a queued message starts for a retake of the writer lease ([5b96c60](https://github.com/geoah/substrate/commit/5b96c60419146c2e365b233313d75cc3caf50eb0))
* **engine:** convert a history that binds a trait by its bare word, or seeds a shipped kind before declaring it ([#1473](https://github.com/geoah/substrate/issues/1473)) ([7d324a9](https://github.com/geoah/substrate/commit/7d324a9960b0f8af60d5720a2a6a818683702380))
* **engine:** convert a history's lines on every core, and write each page's rewrites in one statement ([a17b271](https://github.com/geoah/substrate/commit/a17b27126a38e0ebcecc1bba6e151efa8ac98b0d))
* **engine:** count a string retyped to a reference by the values not yet links, so a release's repository takes the shipped upgrade ([cf52499](https://github.com/geoah/substrate/commit/cf52499af56b080e12465a3f6a32c4af06bff7f9))
* **engine:** erase a long record's history in steps within the compaction pass's bounds, so one erasure never stops the pass ([5d45558](https://github.com/geoah/substrate/commit/5d4555859706f663f5dcebbac56200f6b0692582))
* **engine:** hold a joined turn through one set its context points at, and test that an app's message holds the rest of the turn to its grant ([ff6093e](https://github.com/geoah/substrate/commit/ff6093edb92801ce3ff96c5f3a83a2fd43de3a39))
* **engine:** hold each batch of the compaction pass to a bound in stored bytes as well as lines ([2ae147a](https://github.com/geoah/substrate/commit/2ae147a29be1f4ec0b7ae71d6f3f28c8cb8532d3))
* **engine:** hold the tie between a directory and its row through a failed read ([4f9ee50](https://github.com/geoah/substrate/commit/4f9ee50d4b06c6d05727f64287f1c73a03584160)), closes [#1375](https://github.com/geoah/substrate/issues/1375)
* **engine:** number the thread mark migration 15, since main took 14 ([ab6c35b](https://github.com/geoah/substrate/commit/ab6c35bcf4ddc50152db18e701686b8a8c31b659))
* **engine:** read a 0.x directory once when the boot check holds it to the table ([9aac31d](https://github.com/geoah/substrate/commit/9aac31db354803d62d7c05d03d12f54a52ab20bb))
* **engine:** read a queued message at the run's last turn too, hold the next turn to every sender, and keep a message whose commit answer was lost ([bef91c3](https://github.com/geoah/substrate/commit/bef91c34bce1cc6c83e394576947bdb33856fc45))
* **engine:** refuse Local and the empty time zone, and count added allowed values as a narrowing ([b41b4c9](https://github.com/geoah/substrate/commit/b41b4c92ca2545a2507b77e86e06f580645f0139))
* **engine:** settle a queued message left in doubt before any reply passes it, and hold the next turn to every sender before it reads ([727e313](https://github.com/geoah/substrate/commit/727e31300b45b5d29be64810d99df782b693b33c))
* **engine:** sort every record kind and id, and every repository id, in byte order, whatever the database's locale ([be8d33d](https://github.com/geoah/substrate/commit/be8d33dfd813d1b1e0966bdf5b8e3821c6f5f762))
* **engine:** start a resume that waited for a chat turn when one settles, and show a call once across an attach ([3c65254](https://github.com/geoah/substrate/commit/3c65254aa67dec734b892e1fc2ce30bdd8ed01b0))
* **engine:** start no quiet dismissal for a turn whose thread has already settled ([c524aa5](https://github.com/geoah/substrate/commit/c524aa502a8305975609375fd23870eb79b5ea74))
* **engine:** start the next turn only for the messages it was held to, and never move lastMessage back ([9083e94](https://github.com/geoah/substrate/commit/9083e94411e501be5fab7f22f98e2719a7714731))
* **engine:** sweep orphaned rows at a start without reading every table whole ([34a8ac2](https://github.com/geoah/substrate/commit/34a8ac2197700adf7136d9633614723c9bdd9c22))
* **engine:** take every repository's writer lease before applying a migration, and refuse a retaken lease the database moved under ([d2a238a](https://github.com/geoah/substrate/commit/d2a238a6ee6e0b3bf0cc2e5003038aa203329dfe))
* **engine:** try a take's conversion before the repository it replaces is removed ([c57b805](https://github.com/geoah/substrate/commit/c57b805838f8c111d4885e1d4df2f284e8a5cce3))
* **engine:** write at an open the actor records a repository from before actors links and holds none of ([8cfd28d](https://github.com/geoah/substrate/commit/8cfd28d071367fcd0115cad070ce3aeb40083cc2))
* **kinds:** keep a thread mark's whole history, as every kind that is not bookkeeping does ([5858e19](https://github.com/geoah/substrate/commit/5858e195e51e5f95d4db880f9da0057708078fc9))
* **kit:** a measurement counts only what began in it ([b3c0750](https://github.com/geoah/substrate/commit/b3c07506e7f1e5656340dba2335d7609000202da))
* **kit:** a path's slot stays through its part's going, so its readers are told when one is there again ([f131d72](https://github.com/geoah/substrate/commit/f131d72e33c8549231e6a6d25de3d0c6a98efbd4))
* **observed:** round every product of a rollup's arithmetic on its own, so arm64 and amd64 derive the same bits ([051002c](https://github.com/geoah/substrate/commit/051002cafe00e5d43ba530dfda998f39014f2345))
* **push:** log a push signer failure in the take-back ([#1516](https://github.com/geoah/substrate/issues/1516)) ([ddc083a](https://github.com/geoah/substrate/commit/ddc083ab047d2d3d340085ae99a1dded90ed1175))
* **tasks:** notes render their Markdown and link records as pills, references in Details open, and the suggestion page's controls stop reading as stray glass ([b95886d](https://github.com/geoah/substrate/commit/b95886d14005c4647d33aab1f20e72c6b81daa2f))

## [0.123.1](https://github.com/geoah/substrate/compare/v0.123.0...v0.123.1) (2026-11-09)


### Fixed

* **engine:** refuse enabling a package's webhook trigger without a key ([#1304](https://github.com/geoah/substrate/issues/1304)) ([fdb34c8](https://github.com/geoah/substrate/commit/fdb34c84920cb5f5e2b7faa6628a3c5217f8e987))

## [0.123.0](https://github.com/geoah/substrate/compare/v0.122.0...v0.123.0) (2026-11-09)


### Added

* **metrics:** usage series per repository, anonymized unless SUBSTRATE_METRICS_ANONYMIZE=false ([#1294](https://github.com/geoah/substrate/issues/1294)) ([a92776f](https://github.com/geoah/substrate/commit/a92776f9fa4d84e63bb3b48a196cdfe0dd560de7))
* **providers:** let agents mail, schedule and search Drive through Google, each send waiting for the owner's approval in chat ([#1308](https://github.com/geoah/substrate/issues/1308)) ([e9c8f24](https://github.com/geoah/substrate/commit/e9c8f24b7dbbdccdfab8d33742b231605fb169c6))
* **tasks:** Tasks over any kind with a status, with suggestions and groups per collection ([#1296](https://github.com/geoah/substrate/issues/1296)) ([799e8a1](https://github.com/geoah/substrate/commit/799e8a1f7eee82047d5d3444a04e52de2e665c92))


### Fixed

* **notion:** skip the workspace roster when the token cannot list users ([#1297](https://github.com/geoah/substrate/issues/1297)) ([4a123a1](https://github.com/geoah/substrate/commit/4a123a195e4ef6ae380eda4fd421b4b8c4f7c55e))
* word every sync and sign-in failure as a sentence with the fix ([#1301](https://github.com/geoah/substrate/issues/1301)) ([5465543](https://github.com/geoah/substrate/commit/546554315123e0a92d5b7c2a2ff5ed53e28966a4))

## [0.122.0](https://github.com/geoah/substrate/compare/v0.121.0...v0.122.0) (2026-11-09)


### Added

* **api:** give a stale revision refusal the reason stale_revision ([#1278](https://github.com/geoah/substrate/issues/1278)) ([2cdbe31](https://github.com/geoah/substrate/commit/2cdbe311d2066634a5542a17244713c6cafbde8f))
* **apps:** build the web kit for npm and publish it with each release, once its packages are opened ([#1289](https://github.com/geoah/substrate/issues/1289)) ([2649868](https://github.com/geoah/substrate/commit/26498680f1d373e94da792c18206c0bcba25b185))
* **apps:** put Tasks on the web, on a web kit every app can share ([#1275](https://github.com/geoah/substrate/issues/1275)) ([9d92f81](https://github.com/geoah/substrate/commit/9d92f815b4877489cc1ebbd2787b931ccef0962b))


### Fixed

* **agents:** teach Moss to count a kind with a list, stop a resent refused read, and list a chat while it runs ([#1285](https://github.com/geoah/substrate/issues/1285)) ([da0f27d](https://github.com/geoah/substrate/commit/da0f27da0f15e5244096ec49658160781c6ea07c))
* **apps:** a retried create in the Swift kit reads its row instead of writing over another device's edit ([6d9783b](https://github.com/geoah/substrate/commit/6d9783b24488b781a82be883da67f3d00643d09c))
* **apps:** the Swift kit drops a write refused at its revision only where the stored record holds a later one ([1290871](https://github.com/geoah/substrate/commit/1290871a3dfee1b6af26f07cb9732b523c7445c1))
* **apps:** the Swift kit's outbox never loses an edit made after a create went, nor parks one behind the device's own change ([b09527d](https://github.com/geoah/substrate/commit/b09527d88d6fd12848ee73e1dfc50c952d76f2d0))
* **console:** list a provider's collections only once it is connected ([#1283](https://github.com/geoah/substrate/issues/1283)) ([5b46a82](https://github.com/geoah/substrate/commit/5b46a82ffa5432f952ed701a4ae3920582199f88))
* **console:** open each page at the top and each collection with its own filters ([#1284](https://github.com/geoah/substrate/issues/1284)) ([156ea46](https://github.com/geoah/substrate/commit/156ea46fc53f625c409abb76af58eefa258254ef))
* **engine:** remove the contacts GitHub's relay addresses made ([#1288](https://github.com/geoah/substrate/issues/1288)) ([42030e0](https://github.com/geoah/substrate/commit/42030e03fed252f5565d360ce87fa206d59f1a5b))
* **providers:** title Gmail threads by subject, and keep reply addresses out of contacts ([#1286](https://github.com/geoah/substrate/issues/1286)) ([52918ad](https://github.com/geoah/substrate/commit/52918ad8ebf2359a444f0d063a8f993e925e8f80))
* **runner:** end an invocation whose host call returns past its deadline ([682ffae](https://github.com/geoah/substrate/commit/682ffae5bf5d997fb9573f0d7c525a2538ad3ddc))

## [0.121.0](https://github.com/geoah/substrate/compare/v0.120.0...v0.121.0) (2026-11-08)


### ⚠ BREAKING CHANGES

* **agents:** an agent whose permissions.writes grants a glob (`*`, `<authority>/*` or `<authority>/<package>/*`) no longer writes through it declarations, triggers, `substrate.reamde.dev/llm/instruction` records or the records of `internal` kinds (threads, messages, provider rows, settings, requests and the rest of the substrate's machinery), and a function the agent runs is held to the same. An agent's declaration write that would convert live records is refused; the owner applies it. An agent meant to write one of those kinds names it in its permissions.writes, for example `substrate.reamde.dev/core/setting`, and its declaration is applied again. Rolling the binary back restores the old reach.
* **catalog:** `GET /api/v1/catalog`, `GET /api/v1/catalog/{id}` and the packages of an authorization plan answer `"tier": "published"` where they answered `"tier": "provider"`. A client that compares the tier compares against `published`, and one that needs to tell a provider from a catalogue reads the new `provider` field. The server needs nothing, and `substratectl catalog` prints `published` in its TIER column. Nothing stored changes, so a rollback answers `provider` again.

### Added

* **agents:** ship Moss, the owner's assistant, and let the owner shape it through instruction records ([#1257](https://github.com/geoah/substrate/issues/1257)) ([71b9560](https://github.com/geoah/substrate/commit/71b9560c106ad7e97b8492591b78c51b3a22ca11))
* applets, A2UI screens the substrate serves, built by Moss's designer ([#1261](https://github.com/geoah/substrate/issues/1261)) ([d79e44c](https://github.com/geoah/substrate/commit/d79e44c322b1c718fbbc03409164a4608808f196))
* **applets:** an applet names its runtime, and a2ui is the one the server runs ([#1269](https://github.com/geoah/substrate/issues/1269)) ([1f69fd5](https://github.com/geoah/substrate/commit/1f69fd5e360e39b4a14c56e623cde193bb57e65a))
* **apps:** bring Substrate Chat up to the console's agent chat ([#1260](https://github.com/geoah/substrate/issues/1260)) ([df8fb58](https://github.com/geoah/substrate/commit/df8fb58209108ec4aeab88808c34edc8156d1022))
* **apps:** open the browser sign-in once the server is found ([39305fa](https://github.com/geoah/substrate/commit/39305fa5a983b2ad9703c482818bcf2d3c3550c6))
* **auth:** let an owner skip the second factor at registration, and ask for a code only of an account that has one ([ab9ba5a](https://github.com/geoah/substrate/commit/ab9ba5a839ab047e2ed1c670bcde2489e26b039a))
* **catalog:** say what each package is for, so a catalogue is a standard collection and no account ([#1256](https://github.com/geoah/substrate/issues/1256)) ([7732e56](https://github.com/geoah/substrate/commit/7732e566cacf5218a7931e3f20958dc60e7b7064))
* **console:** ask an app's approval as one question and name its publisher on one line ([f786db6](https://github.com/geoah/substrate/commit/f786db64f5cd8ecb74773beab1aa93471c64de0a))
* **console:** list providers as rows, plainer welcome, and choose your own contact ([0845fb1](https://github.com/geoah/substrate/commit/0845fb16655fc646d13384f342b96a30c1414de5))
* **console:** make the recovery key in the browser, so a password manager saves it with the login ([ab9ba5a](https://github.com/geoah/substrate/commit/ab9ba5a839ab047e2ed1c670bcde2489e26b039a))
* **console:** mark Applets alpha and Agents, Observations and Providers beta ([#1268](https://github.com/geoah/substrate/issues/1268)) ([ebf2011](https://github.com/geoah/substrate/commit/ebf201178d012454ac4bf96733ea359232993dcf))
* **console:** ship a collection's saved views as records ([#1211](https://github.com/geoah/substrate/issues/1211)) ([9241530](https://github.com/geoah/substrate/commit/924153020fddd4a3d07195918a09f4f8fc618bc6))
* **llm:** make each provider's models records, and let an agent run on a list of them ([#1263](https://github.com/geoah/substrate/issues/1263)) ([2d355ca](https://github.com/geoah/substrate/commit/2d355caabbb061a47609e63f12fc2989703cef26))
* **mcp:** orient an assistant with an overview, a guide by topic, resources and prompts ([#1271](https://github.com/geoah/substrate/issues/1271)) ([647265d](https://github.com/geoah/substrate/commit/647265dc2d2ef58bac063c15e6b41b73be5494bb))
* Moss's builders ask before they build, and applets show what comes due ([#1266](https://github.com/geoah/substrate/issues/1266)) ([ba1e814](https://github.com/geoah/substrate/commit/ba1e8141567e392d68df1b0e6aea2858c91c52db))
* **server:** write the log as JSON when LOG_FORMAT is json ([#1247](https://github.com/geoah/substrate/issues/1247)) ([aa6e141](https://github.com/geoah/substrate/commit/aa6e141c5e9739df977156115eb141d2d986eda8))


### Fixed

* **apps:** link each app's client_uri to the site and name the publisher from SUBSTRATE_APPLE_SITE_NAME ([98100f4](https://github.com/geoah/substrate/commit/98100f4fbb4ebe436521139dd9834388dbba3d81))
* **apps:** open a reply's console links from Chat, and forward /site/ in the Console app ([#1270](https://github.com/geoah/substrate/issues/1270)) ([0bb2052](https://github.com/geoah/substrate/commit/0bb2052c545d5b18784e1067c1619fd9b74cf0ff))
* **apps:** sign Chat in with full access and read whose key each provider runs on ([#1251](https://github.com/geoah/substrate/issues/1251)) ([215740e](https://github.com/geoah/substrate/commit/215740ee5e4379c166bbdc237068bb40e500e341))
* **console:** center a table's empty state in the visible grid ([#1259](https://github.com/geoah/substrate/issues/1259)) ([66c08c3](https://github.com/geoah/substrate/commit/66c08c35c8a4950e00e6a619f4c54ba994011900))
* **console:** drop the landing bar's register button, which the landing already carries ([c42a871](https://github.com/geoah/substrate/commit/c42a8713fa73508327668d6004af9eaebfb81d9f))
* **console:** keep the shell in view under the iPad form bar, and stop zoom and overscroll ([e135f4d](https://github.com/geoah/substrate/commit/e135f4df266b4102df9b3a5bc9db1e9969aa89d2))
* **console:** mint ink ids without crypto.randomUUID, so the console loads over plain http ([#1258](https://github.com/geoah/substrate/issues/1258)) ([043165e](https://github.com/geoah/substrate/commit/043165e3d9108f27f57520d69901122e64b594a8))
* **logging:** quote every binary's lines from its first act and hold a log message constant ([#1249](https://github.com/geoah/substrate/issues/1249)) ([7c16bb3](https://github.com/geoah/substrate/commit/7c16bb38826fa61325f682086dbc4824c3efd765))

## [0.120.0](https://github.com/geoah/substrate/compare/v0.119.0...v0.120.0) (2026-11-06)


### Added

* **api:** delete a repository with both factors and free its name ([a209798](https://github.com/geoah/substrate/commit/a209798922eeaa4065a1c7134b603c97ba40a8ef))


### Fixed

* **api:** guard the console path on the value that reaches the join ([#1241](https://github.com/geoah/substrate/issues/1241)) ([754032d](https://github.com/geoah/substrate/commit/754032d082d3e78daeaba466e5ebcce0f77022fa))
* **console:** widen the door card and keep DNS record rows on one line with copy buttons ([a209798](https://github.com/geoah/substrate/commit/a209798922eeaa4065a1c7134b603c97ba40a8ef))
* **deps:** override the console's minimatch to 11 for the globparts DoS ([#1242](https://github.com/geoah/substrate/issues/1242)) ([508bad7](https://github.com/geoah/substrate/commit/508bad7e23c3acca29448b6ae11e79193b9797ab))
* **engine:** keep the credential ref and a webhook secret out of logs ([#1243](https://github.com/geoah/substrate/issues/1243)) ([b7bf6a0](https://github.com/geoah/substrate/commit/b7bf6a0fb12021df1d9cbb5dc340ed98b0a4e842))
* **engine:** refuse a spend cap past the platform's int instead of truncating it ([#1240](https://github.com/geoah/substrate/issues/1240)) ([c3c2fdd](https://github.com/geoah/substrate/commit/c3c2fdd8966fb790a5bad0bc824cc04e1475e4f8))
* **web:** clear three CodeQL findings in the console and the identity page ([#1244](https://github.com/geoah/substrate/issues/1244)) ([ad8bbee](https://github.com/geoah/substrate/commit/ad8bbeeb482e227552b620b088dbdb4d14f69110))

## [0.119.0](https://github.com/geoah/substrate/compare/v0.118.0...v0.119.0) (2026-11-06)


### ⚠ BREAKING CHANGES

* **sandbox:** a function body that declares network access can no longer open SCTP, MPTCP or raw internet sockets, send with TCP Fast Open, or connect a Unix socket (pathname or abstract). Every function body, with or without network access, now gets EACCES from setsockopt(SOL_SOCKET, SO_LINGER). In a body that declares network access, Python multiprocessing managers and the forkserver start method fail with EACCES. multiprocessing.set_start_method("spawn") or "fork" restores starting processes, but NOT managers: remove multiprocessing.Manager() and anything built on it from such a body, or move the work that uses it into a function that declares no network access. On a host whose seccomp policy refuses the main filter, a body that declares network access or runs outside code is now refused instead of starting with only the connect gate. Nothing else is needed on upgrade; rolling back to an older binary restores the old behaviour, including the isolation gaps this closes.
* **engine:** a PUT, a `substratectl apply` or an agent write that creates a record of a kind whose ids are minted (every kind that is not `internal` and does not declare `ids: {type: named}`) under an id not in the minted shape now answers `422 validation`. The minted shape is 26 lowercase Crockford base32 characters (the first `0` to `7`) or a UUID's canonical lowercase text. To upgrade, create such records with `POST /api/v1/records` (send an `Idempotency-Key` to retry safely) or `substratectl apply` of a document without `metadata.id`, and read the id from the reply; a client that must know the id first writes a UUIDv7 in either spelling, or derives one from its own key. Records already stored keep their ids, and a PUT at an existing id still updates it. An id minted before this change (12 characters of `a-z2-7`) cannot be used to create a record elsewhere: create the copy without an id. Metrics and the Apple provider's mirror kinds are named, so their writers are unaffected. Upgrade the Workouts app first (geoah/substrate `feat/workouts-minted-ids`). A rollback to an older binary quarantines the observations and apple packages, whose stored declarations now carry `ids`; the way back is this binary.

### Added

* **api:** declare the operator defaults wire shape ([#1209](https://github.com/geoah/substrate/issues/1209)) ([9bcb1e3](https://github.com/geoah/substrate/commit/9bcb1e3b81c1b78033df75779bc6148c2bdb2cfa))
* **api:** pace clients behind a listed proxy by X-Forwarded-For ([#1238](https://github.com/geoah/substrate/issues/1238)) ([1ba6225](https://github.com/geoah/substrate/commit/1ba6225df22fba564334caa9c762dd0b52bc556c)), closes [#1114](https://github.com/geoah/substrate/issues/1114)
* **console:** ask a new owner's name and save it as their contact ([#1229](https://github.com/geoah/substrate/issues/1229)) ([d38d547](https://github.com/geoah/substrate/commit/d38d547ed077d9ae61263e6ae2ea81c2af27f9d6))
* **console:** list AI models and operator keys on the Providers page ([#1212](https://github.com/geoah/substrate/issues/1212)) ([0311c59](https://github.com/geoah/substrate/commit/0311c599534ad196ce5952c3ac657847176ab021))
* **console:** read and edit objects and lists of objects in place ([#1198](https://github.com/geoah/substrate/issues/1198)) ([41847c5](https://github.com/geoah/substrate/commit/41847c5bbacd157b38f438574ec3537fbb5ce44b))
* **engine:** refuse chosen ids on new records unless the kind names them ([424751c](https://github.com/geoah/substrate/commit/424751caf53ce8616bfaee3a5ff25d430b32e807))
* **engine:** serve LLM and embeddings on operator keys under a daily allowance ([#1213](https://github.com/geoah/substrate/issues/1213)) ([d6db60c](https://github.com/geoah/substrate/commit/d6db60c694cf3af550196a0a99172bc51201df6d))
* **engine:** supply operator OAuth clients and install listed packages ([#1223](https://github.com/geoah/substrate/issues/1223)) ([b8c23c9](https://github.com/geoah/substrate/commit/b8c23c98d6c23b60da95363f716dc90f606e1a58))
* **kinds:** ship Firecrawl as a provider that can run on the operator's key ([#1221](https://github.com/geoah/substrate/issues/1221)) ([8e88583](https://github.com/geoah/substrate/commit/8e885836cb0b93f4d0b570772162f88619954bb7))
* **mcp:** let Claude Code, Codex and other assistants work a substrate over MCP ([#1214](https://github.com/geoah/substrate/issues/1214)) ([c08b022](https://github.com/geoah/substrate/commit/c08b0227819ae65ebbd2d561c8cb67c0d4af05e8))
* **site:** serve the site's icon as the console's favicon ([#1207](https://github.com/geoah/substrate/issues/1207)) ([9d6e751](https://github.com/geoah/substrate/commit/9d6e751cb61566a0890116627f24f60d467b73ab))
* **tasks:** a Needs you home screen with undoable completion ([#1216](https://github.com/geoah/substrate/issues/1216)) ([fdb7583](https://github.com/geoah/substrate/commit/fdb758336ad4d38c14f729215f1b4bb95e16c000))
* **vocabulary:** add the core contact kind ([#1210](https://github.com/geoah/substrate/issues/1210)) ([ea0fb82](https://github.com/geoah/substrate/commit/ea0fb82254276e9dbcdf0a0a923cb537ac81c3f4))
* **vocabulary:** map the shipped providers' people onto core contacts ([#1222](https://github.com/geoah/substrate/issues/1222)) ([399f91d](https://github.com/geoah/substrate/commit/399f91dbe405cfc5c09d1c978b2c31cf59f87c5a))
* **workouts:** menus grow out of glass buttons, and the island's after-line reads Next on one line ([b0602a3](https://github.com/geoah/substrate/commit/b0602a3ba74e34a9e97bb757773900f6a756ddcf))
* **workouts:** mint record ids instead of slugging names ([0cbcd74](https://github.com/geoah/substrate/commit/0cbcd7488d18e8c6b6915cb50f8be1d12f31def0))
* **workouts:** notes render Markdown and collapse past five lines with Show more ([d0992a1](https://github.com/geoah/substrate/commit/d0992a133ee2758a71baacd1dbb25db47438452b))
* **workouts:** offer the next load when two sessions reached the top of the range ([16dc751](https://github.com/geoah/substrate/commit/16dc751b27ea4e8486bdf7e4a60f267b903f2cc4))
* **workouts:** reps left replace RPE, with why the set ended beside them ([c720d5a](https://github.com/geoah/substrate/commit/c720d5ad31cb64d9b8283faeede5ebbf7e15706f))
* **workouts:** the open set names its exercise, and its contents sit flush with the panel's edge ([87e2203](https://github.com/geoah/substrate/commit/87e220384db7c7e84031ac1e542ea0762cec0482))
* **workouts:** the open set's … sits beside Log, so the header keeps its width for the title ([86402c9](https://github.com/geoah/substrate/commit/86402c925fbca6697cc733c070bc1301d55eaa9f))
* **workouts:** the sample routine shows a warm-up circuit, cues and reps left ([401e7e2](https://github.com/geoah/substrate/commit/401e7e20c67e8a502357942e3e14411d15562b17))
* **workouts:** the session's name is a large title over its length, and the bar keeps one … menu ([af134f4](https://github.com/geoah/substrate/commit/af134f49f10e0aa1decda75462cb638ee78214f9))
* **workouts:** the time the session should end, from today's sets and the plan's rests ([5409ec8](https://github.com/geoah/substrate/commit/5409ec81dbddaffe5a88a5a03182ee0e1bc5a896))
* **workouts:** training 6, with cues beside the set and warm-up circuits run in rounds ([ecb5a95](https://github.com/geoah/substrate/commit/ecb5a95de654cfaa59d851b0247d3245a89d2de3))
* **workouts:** training 7 and the review's fixes to reps left, stop reasons and the offer ([6965265](https://github.com/geoah/substrate/commit/69652657d695cae8c1251493959ca807da9e26b0))
* **workouts:** typed values apply as they are typed, and the open set's three values share one layout ([90b1c71](https://github.com/geoah/substrate/commit/90b1c71c32bff57c2821f4c6134f71707648b5b9))


### Fixed

* **api:** answer 200 to a PUT that changes nothing on a fresh record ([ff41aae](https://github.com/geoah/substrate/commit/ff41aaecdb4a36748f73f568837b6de68c72762d)), closes [#1220](https://github.com/geoah/substrate/issues/1220)
* **console:** draw the border on links styled as outline buttons ([#1230](https://github.com/geoah/substrate/issues/1230)) ([68446b0](https://github.com/geoah/substrate/commit/68446b0f1682d641c6270b1669ac7ffb18676291))
* **console:** keep typed secrets out of the mutation cache on every form ([#1232](https://github.com/geoah/substrate/issues/1232)) ([b5aac81](https://github.com/geoah/substrate/commit/b5aac812811268c2c1a0deb6a6a943678777e507))
* **console:** show provider brand names and plain setup text ([#1234](https://github.com/geoah/substrate/issues/1234)) ([c4a4e39](https://github.com/geoah/substrate/commit/c4a4e3987b6b2cb4340ee16ec1db2db651f9c5ae))
* **deps:** klauspost/compress v1.20.2, for GO-2026-6865 ([#1204](https://github.com/geoah/substrate/issues/1204)) ([fedb81f](https://github.com/geoah/substrate/commit/fedb81f7ba107eab91f846fc57c12306ad165c59))
* **engine:** make an open wait for a new repository's directory write ([#1236](https://github.com/geoah/substrate/issues/1236)) ([bd47b63](https://github.com/geoah/substrate/commit/bd47b634fb49f85719d26b61b20d975d08b163f2))
* **engine:** mark a refused key failing and say so plainly ([#1237](https://github.com/geoah/substrate/issues/1237)) ([1eda773](https://github.com/geoah/substrate/commit/1eda773595dc62d4b54ba4eae2ff3b7391411f4e))
* **llm:** count the usage a dropped Anthropic answer reported ([#1233](https://github.com/geoah/substrate/issues/1233)) ([d01f7aa](https://github.com/geoah/substrate/commit/d01f7aa3df0c4fb0b2f8d594e1d870423e3c5c5b))
* **llm:** seed the provider rows with their vendors' names as labels ([#1235](https://github.com/geoah/substrate/issues/1235)) ([35595df](https://github.com/geoah/substrate/commit/35595df579b4972e2f4e0fe19819d173ab116eba))
* **sandbox:** refuse unchecked connects and TCP Fast Open sends ([#1228](https://github.com/geoah/substrate/issues/1228)) ([cb4e372](https://github.com/geoah/substrate/commit/cb4e3729b3b1ef8192015668420c6a8ea4fb4925))
* **workouts:** a back-off set never takes the load the offer went up to ([d78a58b](https://github.com/geoah/substrate/commit/d78a58ba153e0e9a26dd488bddc96e6eaff51ab4))
* **workouts:** a rated reps left is drawn at full strength ([e449924](https://github.com/geoah/substrate/commit/e449924cda4927728e879536f03579109f7c673c))
* **workouts:** a warm-up in a group names itself, and a warm-up circuit's round says which ([b9cf1ff](https://github.com/geoah/substrate/commit/b9cf1ffc2654781b333932fe07f1d0944b53272d))
* **workouts:** line up the timers' text ([05a287b](https://github.com/geoah/substrate/commit/05a287b8258ef14caebf70db0bf46182a0fd9d30))
* **workouts:** Log's label is cut short at its end beside the …, not shrunk ([63aa8e7](https://github.com/geoah/substrate/commit/63aa8e7661b4cab125127700ecc8f140bd687672))
* **workouts:** name the held sample exercises when a signed-out session uploads ([5444340](https://github.com/geoah/substrate/commit/54443401d4e1c9a4b417df31485575705cd4bd2e)), closes [#1217](https://github.com/geoah/substrate/issues/1217)
* **workouts:** the open set's note sits as far below its title as the values sit below it ([5f2ac2b](https://github.com/geoah/substrate/commit/5f2ac2b11d71efa828ce6232b60723c661a28b7b))
* **workouts:** the reset sits next to the steps on every row, why the set ended before it ([785ba07](https://github.com/geoah/substrate/commit/785ba072763f4e410392773c9a5d09898e0ce9d5))
* **workouts:** the session asks before a load goes up, and a warm-up circuit says so ([1de3c6a](https://github.com/geoah/substrate/commit/1de3c6ab6e220afe63359659188fda8c1a0ddb0d))

## [0.118.0](https://github.com/geoah/substrate/compare/v0.117.0...v0.118.0) (2026-11-05)


### Added

* **tasks:** tasks as cards, + as the tab bar's prominent tab, one-tap list options, reminders off until asked for ([#1192](https://github.com/geoah/substrate/issues/1192)) ([1160166](https://github.com/geoah/substrate/commit/11601667c23b00eee61bddba41ece1e4da7f527b))


### Fixed

* **apps:** turn TestFlight's notify off while each build processes, not after every upload ([#1193](https://github.com/geoah/substrate/issues/1193)) ([36cba2c](https://github.com/geoah/substrate/commit/36cba2ca973556fca033b076a67c3c63952cb83c))

## [0.117.0](https://github.com/geoah/substrate/compare/v0.116.0...v0.117.0) (2026-11-05)


### Added

* **apps:** App Store screenshots for Tasks, Sync, Chat and Console ([#1188](https://github.com/geoah/substrate/issues/1188)) ([b7bbc71](https://github.com/geoah/substrate/commit/b7bbc713093bb19f07b35409240265201ed3e4de))


### Fixed

* **apple:** sign-in marks carry the stacked layers, as the app icons do ([#1190](https://github.com/geoah/substrate/issues/1190)) ([630b1b6](https://github.com/geoah/substrate/commit/630b1b6213072be319fce0b4a56c1dd05babca85))
* **apple:** the console from the App Store opens no registration ([#1189](https://github.com/geoah/substrate/issues/1189)) ([d650fd4](https://github.com/geoah/substrate/commit/d650fd462c74025ea5e622f0457231834a0e33d6))

## [0.116.0](https://github.com/geoah/substrate/compare/v0.115.0...v0.116.0) (2026-11-04)


### Added

* **apple:** mark the app icons with three stacked layers, not an infinity ([#1184](https://github.com/geoah/substrate/issues/1184)) ([17890da](https://github.com/geoah/substrate/commit/17890da58c1843cac289bcbb5486f9669c0e3860))
* **apps:** App Store listings in the tree, applied by mise run apps:store ([#1182](https://github.com/geoah/substrate/issues/1182)) ([aa1942c](https://github.com/geoah/substrate/commit/aa1942c961eb4f96ad8601c62b13f270d1754341))
* **apps:** link the publisher's privacy policy from every app's About ([#1178](https://github.com/geoah/substrate/issues/1178)) ([7fee677](https://github.com/geoah/substrate/commit/7fee6771d4adc93e2959c2659475e90448620169))
* **apps:** one app kit for every Substrate app, on Apple systems and Android ([#1169](https://github.com/geoah/substrate/issues/1169)) ([df67476](https://github.com/geoah/substrate/commit/df67476ae022946dde35f0956cb6c027e5c049fe))
* **apps:** send the iPhone and iPad apps to TestFlight on every release ([#1171](https://github.com/geoah/substrate/issues/1171)) ([8d81981](https://github.com/geoah/substrate/commit/8d81981c200c653642a51d9b10a6133713315afe))
* **console:** let signed-out visitors choose light, dark or system colors ([#1181](https://github.com/geoah/substrate/issues/1181)) ([c836cd0](https://github.com/geoah/substrate/commit/c836cd0e6bed6754ce9a5cfb527ff8322a90f0d2))
* **console:** take the reader's own domain at registration as an advanced option ([#1185](https://github.com/geoah/substrate/issues/1185)) ([f8c3606](https://github.com/geoah/substrate/commit/f8c3606a942f6b37e652950e846edcbaeed8b06a))
* let a deployment add a landing page and brand the sign-in pages ([#1173](https://github.com/geoah/substrate/issues/1173)) ([0bdd76d](https://github.com/geoah/substrate/commit/0bdd76d5f70c1c66fc1300b2a768b21f66df76ee))
* **scope:** an app's scope may name a trait ([#1170](https://github.com/geoah/substrate/issues/1170)) ([116b652](https://github.com/geoah/substrate/commit/116b65224f1c7c89cf67c3a50d3c06feb202c961))
* **vocabulary:** a kind's status binds core's lifecycle trait and names its done and dropped values ([#1176](https://github.com/geoah/substrate/issues/1176)) ([e7b4591](https://github.com/geoah/substrate/commit/e7b45912c53c454e9cfbafa099bf8ffba30c1578))


### Fixed

* **console:** register the render check's repository by label ([#1187](https://github.com/geoah/substrate/issues/1187)) ([dd42ca8](https://github.com/geoah/substrate/commit/dd42ca88c086a53c08bbeb83ccc11ffaa4456f1e))
* **engine:** a filter or order on a name that is a reference on some kinds reads each kind's rows as that kind declares it ([#1183](https://github.com/geoah/substrate/issues/1183)) ([84d7960](https://github.com/geoah/substrate/commit/84d79602fa90a3fe682be1224ee22b5375cc1c2d))
* **engine:** a filter or order on a name that is a state on some kinds reads each kind's own storage ([#1177](https://github.com/geoah/substrate/issues/1177)) ([73a6d31](https://github.com/geoah/substrate/commit/73a6d312c2ab2bf83b3e2b5febf783d560b3a24a))
* **engine:** an exists filter on a money property no longer fails to plan ([#1179](https://github.com/geoah/substrate/issues/1179)) ([f3007e7](https://github.com/geoah/substrate/commit/f3007e7cedca37fd34e231afb0a993957af52ea5))

## [0.115.0](https://github.com/geoah/substrate/compare/v0.114.1...v0.115.0) (2026-11-03)


### ⚠ BREAKING CHANGES

* **apple:** a repository holding Workouts' package under its own authority (`<authority>/training`) is not read or written by this build; the new build's approval installs `substrate.reamde.dev/training` from the authority document, and the owner takes the old package over and copies or deletes its records.
* **apple:** an app built on SubstrateKit no longer asks for `declare:` scopes or `agent` details; a package it brings is published under its authority document and asked for as a `package` detail at the version the build was written against.
* **appsetup:** an app whose approval installs a package with code (functions, agents, triggers, mappings) must ask for scopes that cover what that code reads and writes, or the package's row is blocked `reaches-past-scopes` on the approval page and in the app's set up check. Upgrading: update the app first so its request covers its packages' reach (Substrate Sync's new build asks for the apple and applehealth providers' kinds, health sleep and workouts, and observations; the owner approves it once), then roll the server. A token approved before keeps working for what it reaches; its app's next check reports the blocked row until it is approved again with the wider scopes. Rolling the server back lifts the check.
* **auth:** an app that asked for `declare:~/<package>` or sent an `agent` authorization detail is refused at `/oauth/authorize` and at `POST /api/v1/authorizations/check`; a token already carrying a `declare:` scope no longer authenticates, so the app signs in again. Publish the package under your authority's document and ask for it with a `package` detail instead; an agent ships in such a package. Send `software_version` with the authorization request and `softwareVersion` in the check body. A rollback refuses nothing: an older binary reads the new tokens as before, without the build facts.
* **vocabulary:** a token can no longer create a package under another authority. `POST /api/v1/vocabulary/apply` (and `substratectl apply -f`) of declarations that would create a package under any authority but the repository's own answers 403, and so does `substratectl apply -f` of a shipped provider's or catalogue's files. Instead: 1. Take a provider or a catalogue with `substratectl install <package>`    (`POST /api/v1/catalog/{id}/install`). 2. Take a sample with `substratectl import <sample>`, or rehome its files    with `substratectl apply --as-mine`. 3. Declare your own kinds under your repository's authority (the name you    log in with). Packages a repository already holds under another authority are unaffected and stay writable under their existing source rules. Nothing is stored or migrated, so a rollback to the previous binary restores the old rule with no other change.

### Added

* **agents:** resolve published agents through provider inputs ([c90b0d5](https://github.com/geoah/substrate/commit/c90b0d594d75bf5619269fb8651fc74da783da6b))
* **api:** open window, aggregate, semantic, blob, call and the feed's history to an app's token ([61ae414](https://github.com/geoah/substrate/commit/61ae414a950e50fe29cc153b1e7d08c049ed6649))
* **apple:** import Hevy into Substrate Workouts, seed an exercise library with movements and muscle shares, and add stats ([d72e00d](https://github.com/geoah/substrate/commit/d72e00d9fb2f3ec8fa680a81d86a46212eef7c44))
* **apple:** import Hevy into Substrate Workouts, seed an exercise library with movements and muscle shares, and add stats ([#1156](https://github.com/geoah/substrate/issues/1156)) ([d72e00d](https://github.com/geoah/substrate/commit/d72e00d9fb2f3ec8fa680a81d86a46212eef7c44))
* **apple:** mirror the call scope and the embedding clause in SubstrateKit's sentences ([72ba967](https://github.com/geoah/substrate/commit/72ba967eb7e2bbce12f52f2e6a0a5715b4d2a9ce))
* **apple:** publish Workouts' package closures on the site and keep every published version ([3041530](https://github.com/geoah/substrate/commit/30415307cf46f51be75306157448e1d62966b97a))
* **apple:** publish Workouts' training and trainingcoach packages under substrate.reamde.dev ([140c3f3](https://github.com/geoah/substrate/commit/140c3f30cd3679b73497fbae1abb77b8f5e39456))
* **apple:** retire the declare verb and the agent detail from SubstrateKit and send the build's version ([5f2eaa8](https://github.com/geoah/substrate/commit/5f2eaa8ef874d88f034959a102a0ef555157043a))
* **apple:** serve a page at each claimed callback and refuse a release signed without its associated domain ([66c294c](https://github.com/geoah/substrate/commit/66c294caa95850ba50a63f96b01d2a79a104534e))
* **apple:** show a routine's plan as a session draws it, edit it in place, and tidy its progress ([6ae32de](https://github.com/geoah/substrate/commit/6ae32de309de32071960cee574de8c716d9cc6a4))
* **apple:** sign in through a claimed https callback and find a server from a repository name ([5cb3902](https://github.com/geoah/substrate/commit/5cb39026910be6bcc622737d7fb723caf62a304c))
* **apple:** widen Substrate Sync's scopes to what its packages' code reaches ([8bee3c5](https://github.com/geoah/substrate/commit/8bee3c530885307177044ef6f578acbecd4aa913))
* **appsetup:** hold the code an approval installs to the scopes it approves ([fccea7a](https://github.com/geoah/substrate/commit/fccea7a71a28fd9d6d9b97d1052c578a241dcfb0))
* **auth:** install published packages at approval and retire declare and the agent detail ([dce37a4](https://github.com/geoah/substrate/commit/dce37a4381612e92142afecff5dde78a2f67665f))
* **auth:** name the add-ons a token keeps waiting for their provider ([132fb51](https://github.com/geoah/substrate/commit/132fb51c9479a7831530385ac74f9abbbe0001dd))
* **authorities:** confine and review document-published code ([a848e8f](https://github.com/geoah/substrate/commit/a848e8f04bf1cbe8a43ef868037bf699bb58c7aa)), closes [#1144](https://github.com/geoah/substrate/issues/1144)
* **authorize:** collect package settings and defer optional add-ons ([2b1ed55](https://github.com/geoah/substrate/commit/2b1ed55f42f3763c95c85384e3480c0f75c3120c))
* **auth:** verify an app's publisher through its domain's TXT record ([f4d4883](https://github.com/geoah/substrate/commit/f4d4883cd194a9194cdece27d5b24460c9c08bbf))
* **catalog:** install and refresh authority-published packages ([5e489ce](https://github.com/geoah/substrate/commit/5e489cec531dc3f20c25adf5990573a9652ca3c3))
* **catalog:** name the contracts of published packages and app builds ([6a99c3f](https://github.com/geoah/substrate/commit/6a99c3ff54d74e0a01e0f702a226259790a8de5b))
* **console:** group the collections by package ([#1158](https://github.com/geoah/substrate/issues/1158)) ([f334dd8](https://github.com/geoah/substrate/commit/f334dd8273b1ece7c530312bfe2a71d8df663d56))
* **console:** plan the approval again with the scopes left checked and show what a package's code reaches ([1a1a6e6](https://github.com/geoah/substrate/commit/1a1a6e61f5baecb6cacedf0080afb0f186834cd8))
* **console:** say on each app who publishes it, what it writes as, its build and the packages it needs ([d347760](https://github.com/geoah/substrate/commit/d347760876d6b2c8b9565ed973921cb4be656b04))
* **console:** say on the approval page when an app asked for another repository than the one signed in ([9492fc2](https://github.com/geoah/substrate/commit/9492fc2cac4950511cfb69469db29574e9f3a2b9))
* **console:** say what a call scope runs and what a read scope spends ([6bb5d3a](https://github.com/geoah/substrate/commit/6bb5d3a8b9aec16b6a40b31ebec11a406f772076))
* **console:** show who publishes a package on the approval page and drop the declare and agent rows ([574076a](https://github.com/geoah/substrate/commit/574076a4c9e37f05e08e3389383d5c037854bf98))
* **domains:** bound every _substrate lookup and let the operator name the resolver ([425a933](https://github.com/geoah/substrate/commit/425a9337220f24a836f509ec7365a8fd145a6fc0))
* **domains:** read the _substrate TXT record a domain publishes ([0e8d1d3](https://github.com/geoah/substrate/commit/0e8d1d30609703c716818d34c5f9f25653ac3af4))
* **repository:** verify a repository's name with its domain's TXT record ([e72a5e6](https://github.com/geoah/substrate/commit/e72a5e6cfadaf6a33d042e49a047a5ddbe62b980))
* **scope:** add the call verb and hold a function's reach to the grant ([10e8132](https://github.com/geoah/substrate/commit/10e813242d7be42e8179fbcfa30fd856174aa36d))
* **vocabulary:** declare new packages only under the repository's own authority ([7d23377](https://github.com/geoah/substrate/commit/7d23377e6f7b5ff8df77b905dd5d04e8b6ca8326))


### Fixed

* **api:** count every callee in an app's reach, and bind a published upgrade to the code reviewed ([79854b3](https://github.com/geoah/substrate/commit/79854b381257ed672c1b5b70004cf3e21e0988f7))
* **api:** grow a scoped history page as rows are kept, not from the size the caller asked for ([92899ed](https://github.com/geoah/substrate/commit/92899edea1e58b7eb2c82612a2ce3b30540ad5ba))
* **api:** keep a caller's package or request id to one log line ([feb00e3](https://github.com/geoah/substrate/commit/feb00e3f91c6b969e3fe10199786f266c25d4b0a))
* **api:** keep a refresh's error and reason to one log line ([8976502](https://github.com/geoah/substrate/commit/89765022da5d576d0fda7de1cdb1a36292f5b910))
* **api:** let an app read its own package's row, and keep a package the binary ships out of a document's refresh ([bdf7113](https://github.com/geoah/substrate/commit/bdf711373e9ee3ccbff2ce0a693125cb37e57d6f))
* **api:** list an app's three actor forms in the discovery document ([be662a4](https://github.com/geoah/substrate/commit/be662a4b5311723e7852870f9d5c14ec308bfd44))
* **apple:** check each closure the site publishes with the server's own parser, and keep every document entry whole ([5b8b049](https://github.com/geoah/substrate/commit/5b8b0499770df78c6b63fdc0e60c5778385703ac))
* **apple:** close Workouts' sign-in as soon as the session is kept ([7b2ab57](https://github.com/geoah/substrate/commit/7b2ab573591a0e8c4585e0e0fe44820f26b8430c))
* **apple:** find a server from a repository name typed as an https:// origin ([2f55d9d](https://github.com/geoah/substrate/commit/2f55d9d1d514f981775353a383978f39c9bdfeea))
* **apple:** keep the Console's rejected first sign-in where its retry looks ([8a4ecf5](https://github.com/geoah/substrate/commit/8a4ecf559f744208fe048d78297e649484e5b004))
* **apple:** keep Workouts users' data safe on upgrade and make the Hevy import lossless ([c7d9070](https://github.com/geoah/substrate/commit/c7d9070db11a3e2e53b939c484f19c7723030d37))
* **apple:** let a negative answer the plain resolver cannot confirm still find the parent server ([d653fba](https://github.com/geoah/substrate/commit/d653fba098bcdd9f17e434fc68a9703278a132a7))
* **apple:** make a routine's plan plainly read only and tidy its progress ([#1168](https://github.com/geoah/substrate/issues/1168)) ([7560c8a](https://github.com/geoah/substrate/commit/7560c8ac221a082bf656c90fe669f8e4daaa8da0))
* **apple:** name workout sets by exercise and number, mark done sets, fit the watch ([#1153](https://github.com/geoah/substrate/issues/1153)) ([a8ee65e](https://github.com/geoah/substrate/commit/a8ee65ee0ba09231e0d9ecb602c99980d366cc19))
* **apple:** read a _substrate record with any whitespace after its version ([b114cb1](https://github.com/geoah/substrate/commit/b114cb135eb63bdf3d05177c0c33c942e2b19d02))
* **apple:** say an enable row is set up, as the console does ([7d830b7](https://github.com/geoah/substrate/commit/7d830b72797f532329131f64b8d3d7071affd379))
* **apple:** say what the sign-in field takes in words a person reads ([64ce2f3](https://github.com/geoah/substrate/commit/64ce2f35b3f6efcbeaccc1f6bea909bb247a2e56))
* **apple:** stop discovery on a failed DNS lookup and keep a rejected token to revoke ([2cd0cb4](https://github.com/geoah/substrate/commit/2cd0cb4c6b7028b23c7e5517805ef113d6cf149a))
* **apple:** tell a SERVFAIL from a name without a _substrate record ([69e825d](https://github.com/geoah/substrate/commit/69e825d609843a4345bbafb7afd2facc3f59a3e1))
* **apple:** upload a phone's history after the update instead of deleting it ([0b82628](https://github.com/geoah/substrate/commit/0b8262866106abb0eb400fecf30ff01fa78c23c4))
* **appsetup:** bind an approval's set up to the closures it showed ([a064186](https://github.com/geoah/substrate/commit/a0641865d7023175351b774362c5d4ff29821a80))
* **appsetup:** bind deferred addons to checked candidates ([a0900e4](https://github.com/geoah/substrate/commit/a0900e49b14f37493d6cf4bc201d6c236535b315))
* **appsetup:** hold published agents to the owner's provider choice and deferred add-ons to live consent ([1e1082f](https://github.com/geoah/substrate/commit/1e1082f916066b94d8f55f9c66d2e07e8024186d))
* **appsetup:** install a deferred agent add-on only where its provider input resolves ([3116c23](https://github.com/geoah/substrate/commit/3116c239e2f9e967e4964c36386a6b7420bb4c05))
* **appsetup:** reconcile the approval with the catalog that reads authority documents ([8959286](https://github.com/geoah/substrate/commit/895928697be1b41e5bfedaaf07ef474f4d76c4c1))
* **auth:** distinguish and revoke retired app tokens ([b8873ae](https://github.com/geoah/substrate/commit/b8873ae5178c622370c161d350b983813014f03a))
* **authorities:** hold only outside function bodies to the sandbox's confinement ([1c558cd](https://github.com/geoah/substrate/commit/1c558cdfe2000350693c2f7a6b3262b51d319d13))
* **auth:** read an app's publisher only after the owner signs in, and end a request whose publisher moved ([d07d70e](https://github.com/geoah/substrate/commit/d07d70ec7a8b489fed4f907c7a99a7706e00d4af))
* **auth:** refuse an approval or exchange whose publisher moved ([5991928](https://github.com/geoah/substrate/commit/59919287d440bfbe5a3ad81da1eb99361e6fd582))
* **catalog:** bind installs to every approved dependency ([cdeca55](https://github.com/geoah/substrate/commit/cdeca55c57489ebbbdc07e7ae8cfd7bfb418ef4e))
* **catalog:** clear waiting add-ons after installation ([b27f373](https://github.com/geoah/substrate/commit/b27f37332d4ad70523e54cf57004cb535772fab7))
* **catalog:** count an asking agent's interactions as no reach ([b101249](https://github.com/geoah/substrate/commit/b101249e2b6ef06bf63959917e502634520af40d))
* **catalog:** expose add-on provenance and build hold reasons ([7979f46](https://github.com/geoah/substrate/commit/7979f468625bcef127986b1e9e04f96ab90103f5))
* **catalog:** hold a published package's upgrades when its document moves ([c6cb706](https://github.com/geoah/substrate/commit/c6cb70611a86b0e5570a52945693746f13dbe061))
* **catalog:** leave an unmet requirement to the engine's refusal outside an approval ([57cfa0f](https://github.com/geoah/substrate/commit/57cfa0f0bb4598a5915b6ab9b7dd41458f45d4de))
* **catalog:** never resolve or install a document's package over what the binary ships ([8fe01e3](https://github.com/geoah/substrate/commit/8fe01e331637441c050f61e1a4a372a958897afa))
* **catalog:** place a requirement the binary ships below its floor, as before ([1e8bd60](https://github.com/geoah/substrate/commit/1e8bd6052ef71562c17fcdc74f107ac2e1d54f45))
* **catalog:** send a published upgrade whose reach grows to review ([635d66c](https://github.com/geoah/substrate/commit/635d66c09ee1920e8abbe60c142de258311f6857))
* **console:** explain a held Approve, review a published upgrade before taking it, and say what waits ([d6f58e8](https://github.com/geoah/substrate/commit/d6f58e8b54c2ef5adc1157d0447c8dfa0b6a766e))
* **console:** head each app by its name and say when its token is retired ([fa3c18a](https://github.com/geoah/substrate/commit/fa3c18a39897c3dbcfac0ed9ee2b865fa65a0677))
* **console:** label an unverified app's heading and give its versions and holders their roles ([9fb737b](https://github.com/geoah/substrate/commit/9fb737bd59d48bbf1810c426c315fed02cfea471))
* **engine:** limit unchanged app check-ins to daily writes ([e6b0b7e](https://github.com/geoah/substrate/commit/e6b0b7e4183568c93ee130f79fcc121c2f528040))
* **engine:** list a token whose grant a later decision retired, instead of failing the owner's token list ([58d3733](https://github.com/geoah/substrate/commit/58d37338d99ed1554a87a359d853a34d8c5367ae))
* **repository:** bind a domain check to the proof it read, and keep what the name already publishes ([2bb3f6f](https://github.com/geoah/substrate/commit/2bb3f6f5a98a82b8e502caab3d79a933e32c039b))
* **repository:** read only the public URL when verifying a domain ([2787e50](https://github.com/geoah/substrate/commit/2787e5003ce368f59f6fe07640620d9d48fcf1af))
* **scope:** hold code globs to effective app access ([e33e675](https://github.com/geoah/substrate/commit/e33e6755a85569db3fc4d5b784044d2485be415e))
* **server:** clarify approval and authority wording ([96c7644](https://github.com/geoah/substrate/commit/96c7644b2d2282b8e8db75287af37f1feb17df03))
* **vocabulary:** let the owner repair a quarantined package of another authority ([35c10fb](https://github.com/geoah/substrate/commit/35c10fbd86a60fac6404142eb774f6ac4848aa23))

## [0.114.1](https://github.com/geoah/substrate/compare/v0.114.0...v0.114.1) (2026-11-02)


### Fixed

* **apple:** run the workout coach on Sonnet behind a LiteLLM gateway ([#1150](https://github.com/geoah/substrate/issues/1150)) ([1afe978](https://github.com/geoah/substrate/commit/1afe978ba566d658e6107d8967b0d4cf0c4eca0c))

## [0.114.0](https://github.com/geoah/substrate/compare/v0.113.0...v0.114.0) (2026-11-02)


### ⚠ BREAKING CHANGES

* **engine:** v0.114.0 needs pgvector 0.7.0 or newer (0.8 or newer for the semantic half of hybrid search). Before upgrading, connect to the substrate database (not `postgres`) and run `SELECT extversion FROM pg_extension WHERE extname='vector'`. If it is below 0.7.0: 1. get pgvector 0.7 or newer: with this repository's compose.yaml, run `docker compose pull` and recreate the database container (an image pulled long ago may still carry an older pgvector); on your own Postgres host, install the pgvector 0.7 or newer package; on a managed service, move to an engine version whose pgvector is 0.7 or newer; 2. run `ALTER EXTENSION vector UPDATE` in the substrate database; 3. start the new binary. If the check refuses, nothing is applied to the database, so v0.113.0 still boots on it unchanged and no restore is needed.
* **api:** `app:` is now a reserved actor prefix: an app's token writes under `app:<host>`, and nothing else may claim or declare it. Before upgrading: 1. If any client sends `X-Substrate-Actor` with a value that starts with    `app:`, give it another name. After the upgrade such a request    answers 403. 2. Run `substratectl get substrate.reamde.dev/core/actor` and look for an    id that starts with `app:`. Rename any you find in the package that    declares it and apply the package again. After the upgrade a stored    declaration of one quarantines its package at the next open. To roll back to a release before this one, first revoke every app token: Settings > Apps lists them, or `substratectl token list -o json` shows each token's `scopes`, and `substratectl token revoke <id>` revokes one. An older binary does not know `scopes` and reads an app's token as a full-access one.
* a rollback after this upgrade is a restore. This release carries SQL migrations 0012 to 0018, and v0.113.0 exits at boot on a database that applied them (`the database applied migrations this binary does not carry`). At each repository's first open, repository migration 3 (`name_units_by_unit_records`) runs, the boot upgrade moves core to version 44 and seeds the shipped unit records, and the search index is derived again behind the open. Before upgrading, take a database dump and a data root snapshot (docs/operations.md, Backups). To roll back, stop the server, restore both under the credential key they were taken with, and start v0.113.0.
* **engine:** an agent's query call with q or filter.search and no filter.kinds or kind now answers a tool error. To upgrade: 1. In every agent prompt you wrote that teaches a bare q or filter.search, tell the agent to name kinds from the "Kinds you can read" list in its prompt. 2. Accept the llm sample upgrade (version 24) in the console or through the catalog; an existing repository keeps version 23, whose substrate agent prompt does not mention the rule, until it accepts. A rollback restores the old behaviour with no data change.
* **engine:** `substrate.reamde.dev/llm/thread` gains the status `stopped`, which a turn settles with when the owner stops it (`POST /api/v1/substrate.reamde.dev/llm/thread/{id}/stop`) or the server shuts down mid-turn; the partial reply is kept. A client that switches over `running`, `ok`, `overbudget` and `error` must handle `stopped`. A chat turn no longer ends when its client disconnects: the run continues and is charged, and `GET /api/v1/substrate.reamde.dev/llm/thread/{id}/events` reattaches to it.
* **release:** the `stable` image tag is no longer moved. It stays at v0.113.0, so a deployment that pulls `ghcr.io/geoah/substrate:stable` receives no release after it. Pull `ghcr.io/geoah/substrate:v0` instead: it names the newest v0.x release (v0.113.0 today) and moves with each one, never to a prerelease or back to an older release. Once v1.0.0 ships, `v1` moves the same way and `v0` stays at the last v0.x. The bare `0` tag now moves under the same rule. In compose.yaml, replace `image: ghcr.io/geoah/substrate:stable` with `image: ghcr.io/geoah/substrate:v0`. A deployment that pins a version changes nothing. To roll a deployment back from what `v0` names, pin the version it ran, for example `ghcr.io/geoah/substrate:v0.113.0`; `stable` names that same v0.113.0 image and nothing newer.

### Added

* **agents:** cap daily spend per agent and repository, hold at the cap ([#911](https://github.com/geoah/substrate/issues/911)) ([a489383](https://github.com/geoah/substrate/commit/a48938367c875136a345f3e7a64001ee072d6ff2)), closes [#880](https://github.com/geoah/substrate/issues/880)
* **agents:** give every turn the time, the owner's zone and the records in view ([#1094](https://github.com/geoah/substrate/issues/1094)) ([95f1bac](https://github.com/geoah/substrate/commit/95f1bac1cebf753e36d2cc04c9c8eefdca65544d))
* **agents:** let a bundle offer its functions to the owner's assistant ([#1095](https://github.com/geoah/substrate/issues/1095)) ([fd7cac6](https://github.com/geoah/substrate/commit/fd7cac60d009a8e41e0e73c4397f47541a3db9dc))
* **agents:** link records as substrate URLs and record what a reply mentions ([#1090](https://github.com/geoah/substrate/issues/1090)) ([1884c19](https://github.com/geoah/substrate/commit/1884c198ad4d25886eb658a5d7612a54a013d425))
* **agents:** pin standing context into the cached prompt and seed llm/memory ([#1096](https://github.com/geoah/substrate/issues/1096)) ([2591cc1](https://github.com/geoah/substrate/commit/2591cc1b2d8e07a4398d76a10186a97a14f159c7))
* **agents:** replay a thread's tool exchanges on a follow-up ([#1089](https://github.com/geoah/substrate/issues/1089)) ([4040488](https://github.com/geoah/substrate/commit/4040488fdb3d98b89e3994f3bee680f2e5eabe82))
* **agents:** run a tool or sub-agent in the background and resume the thread with its result ([#1097](https://github.com/geoah/substrate/issues/1097)) ([f59a50f](https://github.com/geoah/substrate/commit/f59a50fa5dca9ccb6e22371284e5617d4124818b))
* **agents:** run independent tool calls concurrently ([#1091](https://github.com/geoah/substrate/issues/1091)) ([bdba923](https://github.com/geoah/substrate/commit/bdba923d877e63c4c0fd859e768d0244873c663e))
* **api:** give apps scoped tokens through a no-registration OAuth flow ([#1084](https://github.com/geoah/substrate/issues/1084)) ([079ff93](https://github.com/geoah/substrate/commit/079ff9318b5aeb6eda4fc751204cea40f218ec9f))
* **api:** let an app ask for full access, and sign the Console app in through it ([0815560](https://github.com/geoah/substrate/commit/08155606c934819ed3340dda32077cec15756a03))
* **api:** let an app declare one approved agent, and install the workout coach from Substrate Workouts ([#1140](https://github.com/geoah/substrate/issues/1140)) ([1a02537](https://github.com/geoah/substrate/commit/1a02537fd76adb26848ae49bf83e5b312770503a))
* **api:** let an app own the package it declares, and the owner take it over ([#1112](https://github.com/geoah/substrate/issues/1112)) ([4b2b105](https://github.com/geoah/substrate/commit/4b2b105407fbd624ebb2128eed1e40aeef332e04))
* **api:** let an app's approval set up its packages, account and webhook, and move the Apple apps onto it ([#1099](https://github.com/geoah/substrate/issues/1099)) ([b001925](https://github.com/geoah/substrate/commit/b001925b2ba46c03bc2925ee7ad0e8ce199d5913))
* **api:** let an app's token talk to agents, decide their requests and tail the change feed ([#1088](https://github.com/geoah/substrate/issues/1088)) ([bb11084](https://github.com/geoah/substrate/commit/bb1108447fa6420fea1e16e4900e006760c21327))
* **api:** let any origin call the server ([#1063](https://github.com/geoah/substrate/issues/1063)) ([aafafd5](https://github.com/geoah/substrate/commit/aafafd558e9a8f0cc9f1c6ea29a50838f54d5ddf))
* **api:** serve the aggregate read on the records route ([#976](https://github.com/geoah/substrate/issues/976)) ([2da28f8](https://github.com/geoah/substrate/commit/2da28f8d0c1463e637d0e819165e42664fd6fc55))
* **api:** show a refused sign-in on sync status outside the console ([#1007](https://github.com/geoah/substrate/issues/1007)) ([5c07c2b](https://github.com/geoah/substrate/commit/5c07c2bb1def30756f6a1a4bf0af5a4d8316e38b))
* **apple:** add a provider package for contacts a device pushes ([#956](https://github.com/geoah/substrate/issues/956)) ([ac85863](https://github.com/geoah/substrate/commit/ac85863ee90237d089bc59edc327a4a3553e2b87))
* **apple:** add macOS, iPadOS and iOS apps that bundle the console and update themselves ([#1023](https://github.com/geoah/substrate/issues/1023)) ([6281004](https://github.com/geoah/substrate/commit/62810042dbf328981b591f8c11bc1cffeec31b2a))
* **apple:** add Substrate Chat, the agent chat as a native iPhone, iPad and Mac app ([#1085](https://github.com/geoah/substrate/issues/1085)) ([734220e](https://github.com/geoah/substrate/commit/734220ec4babe0992c1306544f96757808347ec5))
* **apple:** add Substrate Sync, an iPhone and iPad app that pushes Health, Contacts and Calendar ([#1067](https://github.com/geoah/substrate/issues/1067)) ([77a3085](https://github.com/geoah/substrate/commit/77a30851b9d113c04e345fcb70f7ea33457ec9af))
* **apple:** add Substrate Workouts, strength sessions in a training package it keeps ([#1100](https://github.com/geoah/substrate/issues/1100)) ([d3642e8](https://github.com/geoah/substrate/commit/d3642e82b50129b04f322ddf77f76b7a175bef09))
* **apple:** check for updates at every launch and from the console's Settings ([f917918](https://github.com/geoah/substrate/commit/f91791844e23df768d0bd3c267cb9e7f9cf81182))
* **apple:** edit, reorder and duplicate routines in Substrate Workouts ([#1142](https://github.com/geoah/substrate/issues/1142)) ([ea0baed](https://github.com/geoah/substrate/commit/ea0baed8e5218e92350afaab17e28ee6b79d04d7))
* **apple:** give Substrate and Substrate Sync the family icon ([#1082](https://github.com/geoah/substrate/issues/1082)) ([41e4d39](https://github.com/geoah/substrate/commit/41e4d3910b4d2b8232b986faf6628a1cb8f12558))
* **apple:** give Substrate Workouts one sample routine that shows every feature, and let routines be deleted ([#1127](https://github.com/geoah/substrate/issues/1127)) ([98dd6da](https://github.com/geoah/substrate/commit/98dd6da09c84c937041d655d71072b80b4f12ff4))
* **apple:** keep a large sync running in the background with the system's progress ([#1074](https://github.com/geoah/substrate/issues/1074)) ([2d76048](https://github.com/geoah/substrate/commit/2d7604862ea4a023246830b95b699e17ae16cfc7))
* **apple:** sign the Console app in on the kit's connect screen, and keep its session in the Keychain ([2293afb](https://github.com/geoah/substrate/commit/2293afb85565d1e19d352dc8b69968d74607260e))
* **apple:** sync reminders, places and more Health, add Send to Substrate, and rework the app's screens and errors ([#1070](https://github.com/geoah/substrate/issues/1070)) ([9d72458](https://github.com/geoah/substrate/commit/9d724587f85526850cf1e6d5272246770e775ba1))
* **cli:** add validate -f, the server's declaration checks offline ([#899](https://github.com/geoah/substrate/issues/899)) ([20d57f1](https://github.com/geoah/substrate/commit/20d57f1e8669e8d7b99969e07df742112c573836))
* **cli:** print trigger, sync and bundle lists as JSON or YAML ([#894](https://github.com/geoah/substrate/issues/894)) ([0bba595](https://github.com/geoah/substrate/commit/0bba59562fa9ffa840defd893e0ba184c1b462b6)), closes [#889](https://github.com/geoah/substrate/issues/889)
* **console:** add an All range and connected lines to the timeline ([#1032](https://github.com/geoah/substrate/issues/1032)) ([f43e3c3](https://github.com/geoah/substrate/commit/f43e3c31542f7d5def48426c2bb24f5614836a7e))
* **console:** draw a table's results as tiles of one size ([#1014](https://github.com/geoah/substrate/issues/1014)) ([8ccfabb](https://github.com/geoah/substrate/commit/8ccfabb1127a54de90a57cbda2e82868c06a451e))
* **console:** draw tiles, trends and lab tables in record views ([#1004](https://github.com/geoah/substrate/issues/1004)) ([8310a7e](https://github.com/geoah/substrate/commit/8310a7ed52e8244dfd502daafbc84bbf8c5ec905))
* **console:** draw, import and show Inkidian ink and PDFs ([1caf7f7](https://github.com/geoah/substrate/commit/1caf7f792020630caa943932c4948358803d7cf8))
* **console:** list a metric once on Observations, its sources folded ([#1030](https://github.com/geoah/substrate/issues/1030)) ([a296a54](https://github.com/geoah/substrate/commit/a296a546a158294c540fb553e57fa768defd55d0))
* **console:** mark open-cycle tiles so far and draw lab ranges by type ([#1012](https://github.com/geoah/substrate/issues/1012)) ([4cb54d4](https://github.com/geoah/substrate/commit/4cb54d42e6a9c69043ebad705c991c44c331a0df))
* **console:** set the repository's daily spend cap from Settings ([#1054](https://github.com/geoah/substrate/issues/1054)) ([22889ed](https://github.com/geoah/substrate/commit/22889edeca6724a2bfa3dde567678d824e9f7a2f))
* **console:** show observations and draw record views ([#979](https://github.com/geoah/substrate/issues/979)) ([ee4fee3](https://github.com/geoah/substrate/commit/ee4fee39a65d3caf23c5725d49fbc46debde0b02))
* **core:** add an alert kind the engine raises and resolves ([#910](https://github.com/geoah/substrate/issues/910)) ([c87c12e](https://github.com/geoah/substrate/commit/c87c12e63df27e44445a3363f06cfe299637342e))
* **engine:** alert when a trigger's every run has failed for a window ([#912](https://github.com/geoah/substrate/issues/912)) ([74f1e4e](https://github.com/geoah/substrate/commit/74f1e4e0e9fe308ce8d49c2aeaa2f7750eb78fb8))
* **engine:** answer a webhook 202 after a sealed spool write ([#955](https://github.com/geoah/substrate/issues/955)) ([6a9bcc2](https://github.com/geoah/substrate/commit/6a9bcc2fd4cb1fd8c8b8bc9a0926064258163c12))
* **engine:** clear stale failing alerts and retire synced parks ([#1011](https://github.com/geoah/substrate/issues/1011)) ([a0d1941](https://github.com/geoah/substrate/commit/a0d194154d3187c8b76563eb9910b0b7cc7a6dcb))
* **engine:** derive the observed index from the fold ([#975](https://github.com/geoah/substrate/issues/975)) ([089c1bd](https://github.com/geoah/substrate/commit/089c1bdc56b44d61181e5670150d20669ae88d9f))
* **engine:** read and write quantities through the unit graph behind a switch ([#1017](https://github.com/geoah/substrate/issues/1017)) ([3a2a265](https://github.com/geoah/substrate/commit/3a2a265bca63b674de340e7e589672310096a819))
* **engine:** read semantic candidates from an HNSW index and bound the arm ([#1003](https://github.com/geoah/substrate/issues/1003)) ([b7628e9](https://github.com/geoah/substrate/commit/b7628e92db7e31fe71c7ab5bbde37b3df46db12c))
* **engine:** require kinds in agent searches, listed in the prompt ([#970](https://github.com/geoah/substrate/issues/970)) ([9617c77](https://github.com/geoah/substrate/commit/9617c77bb66c9f537da12cea8912ff163b10159b))
* **engine:** rerun an interrupted agent delivery once after a restart ([#900](https://github.com/geoah/substrate/issues/900)) ([ff151f2](https://github.com/geoah/substrate/commit/ff151f25840dca47be334b76c50be2880eeb2585))
* **engine:** run chat turns detached with thread attach and stop verbs ([#963](https://github.com/geoah/substrate/issues/963)) ([4fc3e59](https://github.com/geoah/substrate/commit/4fc3e59459aaf068a7c7b3708086cfab8031949f))
* **engine:** run due schedule fires in parallel, one per trigger ([#902](https://github.com/geoah/substrate/issues/902)) ([58a89c2](https://github.com/geoah/substrate/commit/58a89c2db46ae8ba15318697ecc2a6ec2e0a982a)), closes [#883](https://github.com/geoah/substrate/issues/883)
* **engine:** seed core unit and conversion records and guard their deletion ([#1016](https://github.com/geoah/substrate/issues/1016)) ([1df276d](https://github.com/geoah/substrate/commit/1df276dbca809d6ea4a26a5476723843f6226952))
* **llm:** cache the static prompt prefix on both wires ([#1092](https://github.com/geoah/substrate/issues/1092)) ([be7445f](https://github.com/geoah/substrate/commit/be7445f75da2418b2f08d1dcc3d2c0dd425e1b72))
* **llm:** keep a thread's last reply and order chats by last activity ([#961](https://github.com/geoah/substrate/issues/961)) ([95c63b7](https://github.com/geoah/substrate/commit/95c63b7f388e4aea7f92daf65850864822124451))
* **llm:** stream the model's reasoning and keep a summary on the turn ([#960](https://github.com/geoah/substrate/issues/960)) ([397ac37](https://github.com/geoah/substrate/commit/397ac372b4e6c2407a07e59164ed4ea630ef8951))
* **llm:** title a thread from its first message, then from its model ([#958](https://github.com/geoah/substrate/issues/958)) ([d1e100b](https://github.com/geoah/substrate/commit/d1e100bb897ffb76b4ce7d5080193d51d5b08356))
* **observations:** add the observed trait and the observation samples ([#974](https://github.com/geoah/substrate/issues/974)) ([51237fc](https://github.com/geoah/substrate/commit/51237fc9f61abc8effffe45343883df211b0cd2b))
* **observations:** read linked sources as one device under priority ([#1026](https://github.com/geoah/substrate/issues/1026)) ([c09250a](https://github.com/geoah/substrate/commit/c09250a2f7f43f503148e5ee280c8cd34496576a))
* **providers:** list WHOOP cycles in the console, titled by date ([#1013](https://github.com/geoah/substrate/issues/1013)) ([7d0a0cd](https://github.com/geoah/substrate/commit/7d0a0cdfcc369edafb88c7b057934ee57911ca67))
* **providers:** receive WHOOP webhooks verified by the door ([#981](https://github.com/geoah/substrate/issues/981)) ([c4ed1e3](https://github.com/geoah/substrate/commit/c4ed1e325e473de3bb710590ba97717d074e2253))
* read and write every quantity through the repository's units ([#1019](https://github.com/geoah/substrate/issues/1019)) ([b13d60f](https://github.com/geoah/substrate/commit/b13d60fe7286f7228b8c73f8a8ebcdf693629450))
* **release:** tag the newest v0.x release image `v0`, drop `stable` ([#877](https://github.com/geoah/substrate/issues/877)) ([08a3bd0](https://github.com/geoah/substrate/commit/08a3bd0cf90c4143c348c9122d7ace485ff7545d))
* **samples:** add an ink sample with note and markup kinds ([f46b536](https://github.com/geoah/substrate/commit/f46b536a51f7e3e59ecd29063c88038f4b02cfcd))
* **samples:** keep the 1h and 1d tiers for shared sensor metrics ([#1035](https://github.com/geoah/substrate/issues/1035)) ([16b788c](https://github.com/geoah/substrate/commit/16b788cbe49b22f1ff86bfb45005647b400cbc51))
* **samples:** make the default assistant a general personal assistant ([#1098](https://github.com/geoah/substrate/issues/1098)) ([c0e364a](https://github.com/geoah/substrate/commit/c0e364aec1fd3f6c27b3446ed56130105da31d20))
* **samples:** move WHOOP's score metrics from health to healthwhoop ([#1028](https://github.com/geoah/substrate/issues/1028)) ([47384f3](https://github.com/geoah/substrate/commit/47384f3adcbbe4b10ad0c78161a2359045a04926))
* **samples:** read meter glucose in mg/dL and mmol/L as one series ([#1031](https://github.com/geoah/substrate/issues/1031)) ([b329e1d](https://github.com/geoah/substrate/commit/b329e1d5c2c102cd0de621460657cc5c8c1dcf30))
* **samples:** turn WHOOP mirror rows into health records ([#977](https://github.com/geoah/substrate/issues/977)) ([4544613](https://github.com/geoah/substrate/commit/4544613c9b5894fd8bb2718a03e78fed1fcc780b))
* **slack:** apply live Socket Mode events from a webhook trigger ([#951](https://github.com/geoah/substrate/issues/951)) ([39ff180](https://github.com/geoah/substrate/commit/39ff180828c0244a624e5f8bec82f6ad60e989e4))
* **slacklive:** move Slack live events to an opt-in bundle and bridge ([#957](https://github.com/geoah/substrate/issues/957)) ([d9f3554](https://github.com/geoah/substrate/commit/d9f3554a8171bb19d5e7b367dd0c65cfe6d10199))
* **synth:** generate one invented person's WHOOP and manual data ([#980](https://github.com/geoah/substrate/issues/980)) ([e8f427e](https://github.com/geoah/substrate/commit/e8f427e1d7e6dbf44014b1cc47d9b7f63987d509))
* **vocabulary:** add a unit graph and generated unit records ([#1015](https://github.com/geoah/substrate/issues/1015)) ([ad1dd5c](https://github.com/geoah/substrate/commit/ad1dd5c0f42e14a88af6feb622d18ae3d26af058))
* **vocabulary:** add the clinical catalogue of FHIR-shaped record kinds ([cac5e2e](https://github.com/geoah/substrate/commit/cac5e2e449a120974462c7651ce39f3b3db1525c))
* **vocabulary:** add the quantity type and the unit table ([#973](https://github.com/geoah/substrate/issues/973)) ([2252162](https://github.com/geoah/substrate/commit/2252162c315efe773c6c4ed80705e25a413fa0f7))
* **vocabulary:** let a blobref declare the mediaTypes of its bytes ([66d9e97](https://github.com/geoah/substrate/commit/66d9e97272e61cbaaca646de75e7fccd1dd4289e))
* **vocabulary:** seed observations, and ship health, labs and environment as first-party catalogues ([#1069](https://github.com/geoah/substrate/issues/1069)) ([5040132](https://github.com/geoah/substrate/commit/5040132b6fbc524ddbae6976e85c0242b1d5d3ef))
* **vocabulary:** seed record page layouts in a console package ([#978](https://github.com/geoah/substrate/issues/978)) ([2e61089](https://github.com/geoah/substrate/commit/2e61089976c8b5eddc0f2d037f23ad80bd3b4ed4))
* **webhooks:** verify provider signatures and bound bodies per trigger ([#972](https://github.com/geoah/substrate/issues/972)) ([3186347](https://github.com/geoah/substrate/commit/3186347798ad04d6a5bdad205392f4a4b5c6d874))


### Fixed

* **agents:** cancel late jobs on stop, bound jobs by their own timeout ([#1131](https://github.com/geoah/substrate/issues/1131)) ([20b9668](https://github.com/geoah/substrate/commit/20b9668af8f35000bffb70f2c9aef5bb3e6268ff))
* **agents:** end a run at its deadline as overbudget, after a last turn ([#896](https://github.com/geoah/substrate/issues/896)) ([997967b](https://github.com/geoah/substrate/commit/997967b5f3fc70dad02595a5810b6a4a16ff4571)), closes [#882](https://github.com/geoah/substrate/issues/882)
* **aggregate:** start a calendar day at its first instant across DST ([#1128](https://github.com/geoah/substrate/issues/1128)) ([dc2cc8c](https://github.com/geoah/substrate/commit/dc2cc8c01a231b4955393fe5e276e1d4df20e7fd))
* **api:** cap login hashing, metric series and slow request bodies ([#925](https://github.com/geoah/substrate/issues/925)) ([dc0d436](https://github.com/geoah/substrate/commit/dc0d436b4cadc764dc99b6e0415fdfe1095fd486))
* **api:** refuse a chat context record an app's token cannot read ([#1129](https://github.com/geoah/substrate/issues/1129)) ([3415cd3](https://github.com/geoah/substrate/commit/3415cd37cfb1b349c4ce12454ac87487bb81260f))
* **api:** refuse scoped writes that map a reference to a hidden kind ([#1125](https://github.com/geoah/substrate/issues/1125)) ([741567b](https://github.com/geoah/substrate/commit/741567b1b6084b2c208b496cd38be21a72e61606))
* **apple:** close the workout coach gaps its first live run showed ([#1143](https://github.com/geoah/substrate/issues/1143)) ([b450583](https://github.com/geoah/substrate/commit/b45058309388791f3b52d62d08fc11acb3ef959c))
* **apple:** end the Console app's sign-in once, for the token that ended, and keep every server's ([2b62771](https://github.com/geoah/substrate/commit/2b6277119081d8f4a27860fef382997707f3571a))
* **apple:** keep a continued sync running in the background, with Health shown month by month ([#1083](https://github.com/geoah/substrate/issues/1083)) ([a3f6598](https://github.com/geoah/substrate/commit/a3f659897fc9f26707cf3632c3408b20dfd32b60))
* **apple:** keep the Health scan between launches, and show Health as behind while history is unsent ([d930fcd](https://github.com/geoah/substrate/commit/d930fcd02d9407ee939557053e4c926c92a470f9))
* **apple:** let a workout session be logged in any order, with a three-part island ([#1110](https://github.com/geoah/substrate/issues/1110)) ([9bc25b4](https://github.com/geoah/substrate/commit/9bc25b499dfa668f04dab750c1d25e42d9fc197a))
* **apple:** save a deleted set at once, pre-fill a rirstop set's reps, keep deletes to one server and never write over a changed package ([#1111](https://github.com/geoah/substrate/issues/1111)) ([c2fd68d](https://github.com/geoah/substrate/commit/c2fd68d67f134776ba63ae26b90342685054122e))
* **apple:** sign in on a Mac in the default browser, not a sheet over the window ([9e88cee](https://github.com/geoah/substrate/commit/9e88ceee9388398959d127873953ff9c83a3c236))
* **apple:** stop re-sending Health history from its first day, and stop flooding the server's spool ([37cd818](https://github.com/geoah/substrate/commit/37cd8185c909ab7643145347b9e2e32b19e0ded8))
* **apple:** teach the workout coach to encode a brought plan, grouped blocks and several medical conditions ([#1141](https://github.com/geoah/substrate/issues/1141)) ([bd7d3a2](https://github.com/geoah/substrate/commit/bd7d3a207537c6af1a63ea0232d205848e423292))
* **beeper:** pause the sync while Beeper Desktop is unreachable ([#1008](https://github.com/geoah/substrate/issues/1008)) ([d676493](https://github.com/geoah/substrate/commit/d676493ec7c24bab95db03b4c59ffdc959557b7f))
* **catalog:** list the catalog without counting every live row once per provider entry ([#1087](https://github.com/geoah/substrate/issues/1087)) ([7adb395](https://github.com/geoah/substrate/commit/7adb3957e8f9b60a79f6c8d7f0e8b60d821b00c7)), closes [#1086](https://github.com/geoah/substrate/issues/1086)
* clear the audit: pin undici and move to Go 1.27.3 ([#1093](https://github.com/geoah/substrate/issues/1093)) ([7fbb396](https://github.com/geoah/substrate/commit/7fbb396329526f3a50e9182a8b1423bf813b1b90))
* **console:** close the ⌘K palette on the first Escape ([a79cab7](https://github.com/geoah/substrate/commit/a79cab7b0fa997c7e88474d6c2f9e50b0750499f))
* **console:** draw a metric's summaries where a chart has no samples ([#1027](https://github.com/geoah/substrate/issues/1027)) ([265f58c](https://github.com/geoah/substrate/commit/265f58c14914a673bdea4333db74d08fe84fdb32))
* **console:** float the sidebar peek below the header row ([03be0fb](https://github.com/geoah/substrate/commit/03be0fbbc76f178c4cee9ddca1c07cb667907bea))
* **console:** keep digit-only search params and reload stale chunks ([#935](https://github.com/geoah/substrate/issues/935)) ([731bd96](https://github.com/geoah/substrate/commit/731bd96e3f7e7a187a146307b0185e9659858033))
* **console:** keep unsent chat messages and say why a send failed ([#1042](https://github.com/geoah/substrate/issues/1042)) ([aa9b254](https://github.com/geoah/substrate/commit/aa9b254cc458f5007b432dc49d6c5c319a6b9eff)), closes [#1038](https://github.com/geoah/substrate/issues/1038)
* **console:** list the catalogues' kinds with your data, not as machinery ([c1bb750](https://github.com/geoah/substrate/commit/c1bb750c344e30f6baece60f82f39a44033d2c5b))
* **console:** omit empty optional fields from a record create ([610092b](https://github.com/geoah/substrate/commit/610092bc79dcf13e989d726939482e1ba1c99ae9))
* **console:** render markdown links in chat replies ([#1041](https://github.com/geoah/substrate/issues/1041)) ([7b428b9](https://github.com/geoah/substrate/commit/7b428b92c753d9d06c3250fa35f5b027db5b998b))
* **console:** split the clinical kind names into known words ([d10034d](https://github.com/geoah/substrate/commit/d10034dfc425c758f19a9f0693976c9ffb4c1d90))
* **dev:** put the real uv first on every dev start and skip PEP 723 cases below python 3.11 ([#1050](https://github.com/geoah/substrate/issues/1050)) ([17decee](https://github.com/geoah/substrate/commit/17decee7a50842912c687a8a75a67131698a4642))
* **egress:** name the gate and its allowlist variable on a refusal ([#895](https://github.com/geoah/substrate/issues/895)) ([225492d](https://github.com/geoah/substrate/commit/225492d63415d0db67c91d8171a7e9e8f8443e92)), closes [#886](https://github.com/geoah/substrate/issues/886)
* **engine:** admit a webhook delivery in one changelog transaction ([#954](https://github.com/geoah/substrate/issues/954)) ([5c01301](https://github.com/geoah/substrate/commit/5c013012c4c4e1b25544a8c5389c538a5dc9fe20))
* **engine:** bound agent function calls by their declared timeout ([#965](https://github.com/geoah/substrate/issues/965)) ([5c177e0](https://github.com/geoah/substrate/commit/5c177e0137f22a5a074a76366f9b44ad45131b1c))
* **engine:** bound agent searches, tool calls and tool results ([#964](https://github.com/geoah/substrate/issues/964)) ([94ddccf](https://github.com/geoah/substrate/commit/94ddccfc5b44570be1771f202d7a602903d6e55c))
* **engine:** cache RRULE positions and read trigger runs via refs ([#931](https://github.com/geoah/substrate/issues/931)) ([19b1579](https://github.com/geoah/substrate/commit/19b1579ed72f14e98da33a332362754f4d0fabee)), closes [#874](https://github.com/geoah/substrate/issues/874) [#872](https://github.com/geoah/substrate/issues/872) [#835](https://github.com/geoah/substrate/issues/835)
* **engine:** clear a thread's lease when it settles, and leave a newer claim alone ([#1051](https://github.com/geoah/substrate/issues/1051)) ([576c99a](https://github.com/geoah/substrate/commit/576c99aaba3af7ebdcfea37da3af90a6e26d2a2f)), closes [#1038](https://github.com/geoah/substrate/issues/1038)
* **engine:** compare typed filters by value when filter.kinds is absent ([#1053](https://github.com/geoah/substrate/issues/1053)) ([a0cabbe](https://github.com/geoah/substrate/commit/a0cabbe12ea48e5b257b63296f978813cde3301e))
* **engine:** contain a panicking record trigger and stamp its last pass ([#908](https://github.com/geoah/substrate/issues/908)) ([6f86b41](https://github.com/geoah/substrate/commit/6f86b417df3564fb0bac99ec4021b42d2718a564))
* **engine:** decode a write tool input sent as a JSON string ([#903](https://github.com/geoah/substrate/issues/903)) ([993f02a](https://github.com/geoah/substrate/commit/993f02af4eb209a2f15c8559c7d5bc4771112bf3))
* **engine:** embed a declared body from its column ([#1001](https://github.com/geoah/substrate/issues/1001)) ([9054d7d](https://github.com/geoah/substrate/commit/9054d7d771470bccd413763a5d76061f3951c8e5))
* **engine:** erase sealed orphans when a repository opens as its writer ([#1049](https://github.com/geoah/substrate/issues/1049)) ([8991e71](https://github.com/geoah/substrate/commit/8991e7140859638242323c9413960688f2f653b0))
* **engine:** fall back to ts_rank order when BM25F scoring times out ([#967](https://github.com/geoah/substrate/issues/967)) ([725bdf3](https://github.com/geoah/substrate/commit/725bdf321a934c26c78f5c9d5e802c73c654eba0))
* **engine:** hold a shipped record any hand but its shipper wrote ([#1048](https://github.com/geoah/substrate/issues/1048)) ([62cc196](https://github.com/geoah/substrate/commit/62cc1960893e1e61e0f7479241f66f1a0149f3be)), closes [#950](https://github.com/geoah/substrate/issues/950)
* **engine:** index an observed point at 0001-01-01T00:00:00Z ([#1033](https://github.com/geoah/substrate/issues/1033)) ([b2a3b06](https://github.com/geoah/substrate/commit/b2a3b064baf5ed6bcafbef341731034fbb318924))
* **engine:** keep an embed queue row when its record read fails ([d9d45ee](https://github.com/geoah/substrate/commit/d9d45eea1a29b3c25e449ab72d686b272e43443b))
* **engine:** let an owner's write go ahead of waiting background writers ([#905](https://github.com/geoah/substrate/issues/905)) ([efbc1b4](https://github.com/geoah/substrate/commit/efbc1b45d09f5b6e5c7d404cc020800c1386ea08)), closes [#893](https://github.com/geoah/substrate/issues/893)
* **engine:** let webhook admission go ahead of waiting background writers ([#952](https://github.com/geoah/substrate/issues/952)) ([a50b39d](https://github.com/geoah/substrate/commit/a50b39d96b73950290466f1b6c50ed2ffa6d9539))
* **engine:** match the resolution sweep's threads to their messages through refs ([#1072](https://github.com/geoah/substrate/issues/1072)) ([17c355b](https://github.com/geoah/substrate/commit/17c355b928337b88f0715a548015b00f5b5f288c))
* **engine:** name the data root in rollback repair and stamp dialect 2 ([#1126](https://github.com/geoah/substrate/issues/1126)) ([963c535](https://github.com/geoah/substrate/commit/963c53581b116b07ca23bcedd8226df3f5ee78fb))
* **engine:** pack embed requests and move a refused value back ([#1002](https://github.com/geoah/substrate/issues/1002)) ([9153eaa](https://github.com/geoah/substrate/commit/9153eaada75ad61f0bd8d4d30b96f065c1c36721))
* **engine:** price cached prompt tokens at the row cache rates ([#1006](https://github.com/geoah/substrate/issues/1006)) ([818412a](https://github.com/geoah/substrate/commit/818412a43e27b0c6b95bf26cc5de2e7aa7e66f13))
* **engine:** re-derive a row the index pass skipped before a restart ([#876](https://github.com/geoah/substrate/issues/876)) ([df50f2c](https://github.com/geoah/substrate/commit/df50f2c2421d6a52c5d13d6e017458e2ab5d2e56)), closes [#868](https://github.com/geoah/substrate/issues/868)
* **engine:** re-derive only moved rows on apply, search index later ([#904](https://github.com/geoah/substrate/issues/904)) ([5c4b874](https://github.com/geoah/substrate/commit/5c4b87493bbaf682ba345fef2d8b38ff32485b27)), closes [#888](https://github.com/geoah/substrate/issues/888)
* **engine:** read exact mapping probes through the props index ([#953](https://github.com/geoah/substrate/issues/953)) ([c625022](https://github.com/geoah/substrate/commit/c6250227abc5d5f068937b24d26302be87503584))
* **engine:** read search statistics outside the search budget ([#969](https://github.com/geoah/substrate/issues/969)) ([83d344d](https://github.com/geoah/substrate/commit/83d344dd361d311ef830f2c332bf4c4dd60cbbb4))
* **engine:** read thread transcripts and reference filters via refs ([#930](https://github.com/geoah/substrate/issues/930)) ([36910b3](https://github.com/geoah/substrate/commit/36910b32ef677bb41841b88dee9928dc2cbd5691)), closes [#798](https://github.com/geoah/substrate/issues/798)
* **engine:** refuse to boot on pgvector below 0.7 before migrating ([#1130](https://github.com/geoah/substrate/issues/1130)) ([b724270](https://github.com/geoah/substrate/commit/b724270d97ea2342748c48fa738d2e3bd55c0328))
* **engine:** request a sync when an account reconnects ([#1005](https://github.com/geoah/substrate/issues/1005)) ([f155837](https://github.com/geoah/substrate/commit/f155837845cd342fb213c5688f6847dcff7604f8))
* **engine:** retake the writer lease from this process's own orphaned session, and reap it in seconds ([#1080](https://github.com/geoah/substrate/issues/1080)) ([4c928a1](https://github.com/geoah/substrate/commit/4c928a16b85f5fc99e5b47f0f3d364d265f6712a))
* **engine:** settle a sub-agent's thread when its parent's deadline ends mid-write ([#1046](https://github.com/geoah/substrate/issues/1046)) ([07d7ddd](https://github.com/geoah/substrate/commit/07d7ddd24d3076ee79e3be4e2b0560e9c3f07ecd)), closes [#819](https://github.com/geoah/substrate/issues/819)
* **engine:** stop a failed message write leaving its thread `running` ([#966](https://github.com/geoah/substrate/issues/966)) ([cc23bbc](https://github.com/geoah/substrate/commit/cc23bbc12351a8bf45607a8480ac2ce24634e3e1))
* **engine:** stop refreshing a credential refused with invalid_grant ([#909](https://github.com/geoah/substrate/issues/909)) ([b90f208](https://github.com/geoah/substrate/commit/b90f20854616cbebf00db5b7094076061ec85f82))
* **engine:** walk a record trigger's backlog one caller at a time ([#1010](https://github.com/geoah/substrate/issues/1010)) ([cc67fe2](https://github.com/geoah/substrate/commit/cc67fe227a44e77cc47c6b4e13bb5a5752796a00))
* **export:** keep listed blob bytes until the export stream ends ([#1025](https://github.com/geoah/substrate/issues/1025)) ([19614a3](https://github.com/geoah/substrate/commit/19614a3d3e89bbe8f3cd432c177e68209c7301e7))
* **google:** report an account erroring while any stream is broken ([#933](https://github.com/geoah/substrate/issues/933)) ([e905861](https://github.com/geoah/substrate/commit/e905861b00b3e5ec84fc8bab271e41230a20d1a4)), closes [#817](https://github.com/geoah/substrate/issues/817) [#818](https://github.com/geoah/substrate/issues/818)
* **llm:** head a new thread with the plain text of its first message ([#962](https://github.com/geoah/substrate/issues/962)) ([a0cd149](https://github.com/geoah/substrate/commit/a0cd149b1ea9b508be5be5e4c890560731a78740))
* **oauth:** back off refused refreshes and time out token calls ([#929](https://github.com/geoah/substrate/issues/929)) ([1b8f2de](https://github.com/geoah/substrate/commit/1b8f2de83a39f690ae99f4c19877432fef9abd7a))
* **oauth:** keep a rotated refresh token when its store fails ([#1009](https://github.com/geoah/substrate/issues/1009)) ([d253907](https://github.com/geoah/substrate/commit/d2539077a30b7311f0bd2f008872ef9b76087dae))
* **observations:** refuse a code over 255 characters with a 422 ([#1029](https://github.com/geoah/substrate/issues/1029)) ([d058043](https://github.com/geoah/substrate/commit/d05804371a2e84c52e42c4c3c15c3e4fed9d2c46))
* **providers:** pin requests 2.34.2 and lint every bundle's Python ([#932](https://github.com/geoah/substrate/issues/932)) ([4285b8f](https://github.com/geoah/substrate/commit/4285b8f4fa2d3846560e5cb24bb06471be60f72a))
* **sandbox:** list each missing layer and its reason when DEGRADED ([#898](https://github.com/geoah/substrate/issues/898)) ([5eb39de](https://github.com/geoah/substrate/commit/5eb39de7df60b3ac341617869e56e940c8be480b))
* **sandbox:** refuse body signals to the server's pid, group and pid 1 ([#927](https://github.com/geoah/substrate/issues/927)) ([0fca64c](https://github.com/geoah/substrate/commit/0fca64c7b0049bd36f2d2190ab04e1cfe306b561)), closes [#831](https://github.com/geoah/substrate/issues/831)
* **search:** keep deleted records from filling semantic candidates ([#1135](https://github.com/geoah/substrate/issues/1135)) ([9c47f74](https://github.com/geoah/substrate/commit/9c47f740ef4653ab8b2816ce87689cc2bd3fbcb2))
* **search:** rank a cold common word's newest matches instead of answering 503 ([#1052](https://github.com/geoah/substrate/issues/1052)) ([aca9780](https://github.com/geoah/substrate/commit/aca9780d9f005b269994886b3c21a35eeb66727d)), closes [#968](https://github.com/geoah/substrate/issues/968)
* **server:** drain watch streams at shutdown and log 503 causes ([#928](https://github.com/geoah/substrate/issues/928)) ([f5b661c](https://github.com/geoah/substrate/commit/f5b661c67728f75903449e589b6edbe8063f2fc9))
* **sync:** mark only the parked delivery's stream as erroring ([#901](https://github.com/geoah/substrate/issues/901)) ([9222afd](https://github.com/geoah/substrate/commit/9222afddf841a85c7ed2e9a0a8665a637f4a372c))
* **vocabulary:** align the clinical kinds with FHIR codes and GP Connect ([4f494cd](https://github.com/geoah/substrate/commit/4f494cd7794debd534d5b08aa54da1617c043477))
* **webhooks:** refuse a NUL part name and set aside refused spool files ([#1132](https://github.com/geoah/substrate/issues/1132)) ([16bf527](https://github.com/geoah/substrate/commit/16bf527e2f1177e121b6257204f229ee6b8ec82b))

## [0.113.0](https://github.com/geoah/substrate/compare/v0.112.1...v0.113.0) (2026-10-07)


### ⚠ BREAKING CHANGES

* **deps:** the server and `substratectl --dsn` now parse `DATABASE_URL` with pgx 5.11, which reads a connection string as libpq does. Most URLs are unaffected. Before upgrading, run `psql "$DATABASE_URL" -c 'select 1'`: libpq refuses the same URLs with the same messages, so a URL psql connects with boots the server, and one it refuses names the part to rewrite. The shapes 5.10 accepted and 5.11 refuses: a `+` meant as a space in a query value (write `%20`); an unencoded `@` or space in the password or any other part (write `%40` or `%20`); an unencoded `=` or `#` in a query value (write `%3D` or `%23`; `options=-c search_path=public` becomes `options=-c%20search_path%3Dpublic`); a stray `%` not followed by two hex digits (write `%25`); a bare IPv6 host (write `postgres://[::1]/db`); a keyword/value string with a backslash (double it). Two shapes parse differently rather than fail: a key repeated in the query now takes its last value, not its first, and in a multi-host URL each host keeps its own port instead of sharing the last one. A URL rewritten this way also works on v0.112.1. The URL never blocks a rollback; the schema migration this release carries does, see the vocabulary entry.
* **vocabulary:** a function or agent whose `permissions.writes` names `substrate.reamde.dev/core/token`, `substrate.reamde.dev/core/credential` or `substrate.reamde.dev/core/recoverykey` is refused at `POST /api/v1/vocabulary/apply`, catalog import and install with `422`. One already stored quarantines its whole package at the first boot: the repository opens and serves, but every kind of that package is unreadable and unwritable and its triggers skip until the corrected closure is applied, and the boot logs `quarantining a stored closure that no longer loads under this binary` at ERROR, twice on the first boot and once on every later one. `substratectl bundle list` names every quarantined package and `substratectl bundle status <id>` prints the reason (its "re-install the bundle" hint applies to a catalog package only). Delete the entry from `permissions.writes`, then apply the package's corrected documents, the whole package, with `substratectl apply -f`: a closure that admits clears the quarantine. Installed code no longer revokes a token: a function's `delete` effect and an agent's `write` of a token delete answer `403`, and a policy judge's accept of a proposed token delete leaves the proposal `proposed` and escalates it to the owner (its audit reads `escalated`). The owner revokes with `substratectl token revoke <id>`, from the console, or by accepting the escalated proposal. Globs never reached these kinds, so `writes: ["*"]` is unaffected, and no shipped bundle or sample names them. This release also carries SQL migration `0011_index_reprojections`, applied by the first boot before any repository opens; after it, v0.112.1 exits at boot with `the database applied migrations this binary does not carry`. Take a database dump and a data root snapshot before upgrading (docs/operations.md, Backups): a rollback is starting v0.112.1 on both copies, which loads such a package again and lets its code delete tokens again.

### Added

* **agents:** count the child chain's writes on sub-agent tool rows ([#804](https://github.com/geoah/substrate/issues/804)) ([2433223](https://github.com/geoah/substrate/commit/2433223cb78942b685e5f6d5d7222a85488d62ee)), closes [#70](https://github.com/geoah/substrate/issues/70)
* **agents:** stamp the callable identity on llm/message tool rows ([#790](https://github.com/geoah/substrate/issues/790)) ([b614980](https://github.com/geoah/substrate/commit/b61498027966effdc9827cca0e68bf2965c02656))
* **api:** accept a list of targets in filter.referencing.refs ([#794](https://github.com/geoah/substrate/issues/794)) ([1fcef76](https://github.com/geoah/substrate/commit/1fcef7692412282c812eb2e67cec40d0e8c8aa1f))
* **console:** edit what an agent can see and change in the chat panel ([#814](https://github.com/geoah/substrate/issues/814)) ([1750fc2](https://github.com/geoah/substrate/commit/1750fc2f0b1b8bef4ed5ecef4fcf2622733df8c6))
* **console:** show an agent's spend by day, week and month ([#816](https://github.com/geoah/substrate/issues/816)) ([c00cc45](https://github.com/geoah/substrate/commit/c00cc451d1a81bea3a1e16c581729885495be613))
* **engine:** snapshot with --base links unchanged segments ([#857](https://github.com/geoah/substrate/issues/857)) ([dfb8598](https://github.com/geoah/substrate/commit/dfb85986875f513d9d225cbd50faca633aeb50e7))
* **release:** tag the newest release image `stable` ([#848](https://github.com/geoah/substrate/issues/848)) ([7355382](https://github.com/geoah/substrate/commit/735538258a257b2a610715adde511e8232b34b0c))
* **vocabulary:** store a field's default in each object a write sends ([#791](https://github.com/geoah/substrate/issues/791)) ([8eb7dcf](https://github.com/geoah/substrate/commit/8eb7dcf784ac9084f7e3df4c9457fba20e846860)), closes [#248](https://github.com/geoah/substrate/issues/248)
* **vocabulary:** title a trigger from its optional `label` ([#789](https://github.com/geoah/substrate/issues/789)) ([8c93530](https://github.com/geoah/substrate/commit/8c93530b3bf0a8ceaa6dc21734ffb31d97bc5dce)), closes [#118](https://github.com/geoah/substrate/issues/118)


### Fixed

* **console:** ask the last-chatted agent that can declare a kind ([#805](https://github.com/geoah/substrate/issues/805)) ([8a3887e](https://github.com/geoah/substrate/commit/8a3887e0a00effe55204405dd498c846ffe18fc9))
* **console:** clear the npm audit advisories ([#865](https://github.com/geoah/substrate/issues/865)) ([e971db2](https://github.com/geoah/substrate/commit/e971db20f69ea17799d426a10e6911b56b279e4d))
* **console:** match held copies to catalog entries by origin stamp ([#815](https://github.com/geoah/substrate/issues/815)) ([799b52f](https://github.com/geoah/substrate/commit/799b52fe887f817b67ca69f4a3dc955ec6aaea16)), closes [#448](https://github.com/geoah/substrate/issues/448)
* **console:** mount the nuqs adapter inside the router ([#864](https://github.com/geoah/substrate/issues/864)) ([ced0db1](https://github.com/geoah/substrate/commit/ced0db1a9db5176be44a3daa34cd56619a0ee295))
* **console:** save changes to a view without keeping its old filters ([#811](https://github.com/geoah/substrate/issues/811)) ([dbbc106](https://github.com/geoah/substrate/commit/dbbc106acf0224e3f4ab9fe62c1d9217219bf5a0))
* **console:** say how many of a group's rows are on other pages ([#813](https://github.com/geoah/substrate/issues/813)) ([dc356af](https://github.com/geoah/substrate/commit/dc356af99761aafa04486ea13281088f9af6c389)), closes [#679](https://github.com/geoah/substrate/issues/679)
* **deps:** parse `DATABASE_URL` the way libpq does (pgx 5.11) ([a111f19](https://github.com/geoah/substrate/commit/a111f197aba84369ad4a14ee9a4ea3f80b004721))
* **engine:** answer a list by reference from the refs index ([#862](https://github.com/geoah/substrate/issues/862)) ([1901d57](https://github.com/geoah/substrate/commit/1901d5771d47c367053bfb9f6a62d41cbeb56a61))
* **engine:** count and convert a kept kind whose propertytype moves ([#810](https://github.com/geoah/substrate/issues/810)) ([2842b7a](https://github.com/geoah/substrate/commit/2842b7ae1ace1de2ebb7aaa3a03e8c84d7294c9d))
* **engine:** count due schedule fires as pending or in flight ([#866](https://github.com/geoah/substrate/issues/866)) ([f814e7b](https://github.com/geoah/substrate/commit/f814e7b5c3a3f93597fddbf2c87c18361e65e982))
* **engine:** index a parked package's rows under its stored declaration ([#793](https://github.com/geoah/substrate/issues/793)) ([275f572](https://github.com/geoah/substrate/commit/275f572cc51bbc96e20fb04a31c851cbd526dbd3))
* **engine:** log a function body's lines as it writes them ([#861](https://github.com/geoah/substrate/issues/861)) ([ee98bb3](https://github.com/geoah/substrate/commit/ee98bb37cde324e8bf17136c6d41dd1e1297cde1))
* **engine:** pace the changelog digest and pause it while a body runs ([#859](https://github.com/geoah/substrate/issues/859)) ([2c4ca44](https://github.com/geoah/substrate/commit/2c4ca444d004ac5c31c67015528c0b3e49c31c3a))
* **engine:** re-derive a reshaped kind's indexes behind the open ([#858](https://github.com/geoah/substrate/issues/858)) ([f4ebe5f](https://github.com/geoah/substrate/commit/f4ebe5f7deed4de2c92229ddd52785846f50bf88))
* **engine:** report a quarantined package's reason from bundle status ([#851](https://github.com/geoah/substrate/issues/851)) ([cfb654d](https://github.com/geoah/substrate/commit/cfb654dd1632dc443f44897cca6522ec9326cc78))
* **engine:** start a due schedule fire without waiting for the record triggers ([#867](https://github.com/geoah/substrate/issues/867)) ([32918ad](https://github.com/geoah/substrate/commit/32918ad71086218e1601c5b12bb022e959dd93fa))
* **image:** pull a registry ref before image:smoke boots it ([#856](https://github.com/geoah/substrate/issues/856)) ([5aeb8fc](https://github.com/geoah/substrate/commit/5aeb8fcb7bbc6c3e4e600e24627f20a6762f1d0a))
* **llm:** stop the Anthropic client reading the host environment ([#853](https://github.com/geoah/substrate/issues/853)) ([5f8e890](https://github.com/geoah/substrate/commit/5f8e89023d60ac15a6e7b3939aa56e4942901fdf))
* **providers:** bound every syncgmail phase by the invocation clock ([#863](https://github.com/geoah/substrate/issues/863)) ([c299fc9](https://github.com/geoah/substrate/commit/c299fc943b65cac4e9acac74014a0318884c9647))
* **providers:** stop a slow Gmail message from holding an account ([#860](https://github.com/geoah/substrate/issues/860)) ([a644b75](https://github.com/geoah/substrate/commit/a644b756e01b850fa0c7670644979e955d6e6a49))
* **release:** never move the `stable` image tag to an older release ([#855](https://github.com/geoah/substrate/issues/855)) ([d934bf6](https://github.com/geoah/substrate/commit/d934bf6341dcd2bdaf48638ca9d4f18182b15e1a))
* **release:** tag a release only after its own commit passed ci ([#849](https://github.com/geoah/substrate/issues/849)) ([8ed522b](https://github.com/geoah/substrate/commit/8ed522bccd4da955f267149c3ac74b721344687f))
* **slack:** fetch threads with new replies before watch re-checks ([#844](https://github.com/geoah/substrate/issues/844)) ([0240b9a](https://github.com/geoah/substrate/commit/0240b9a142e1406aed816ee472f27803f9d9537b))
* **vocabulary:** refuse core/token in function and agent writes ([1ff1b5e](https://github.com/geoah/substrate/commit/1ff1b5edfcbddec51834d40b42de139ae687ade1))

## [0.112.0](https://github.com/geoah/substrate/compare/v0.111.1...v0.112.0) (2026-09-29)

### ⚠ BREAKING CHANGES

* **vocabulary:** require trigger.source and recordpatchpolicy.action ([#787](https://github.com/geoah/substrate/issues/787)) ([9594691](https://github.com/geoah/substrate/commit/959469138dcf92908c2212de82ce3d01de1791f8))

* **Breaking:** `trigger.source` and `recordpatchpolicy.action` are required, and an older binary cannot open the upgraded core
  1. Do not roll a server back past this release once it has opened a
     repository.
  2. If the server logs the refusal above, or `substratectl catalog` lists it
     under "the upgrade is blocked", list the rows without the value:

     ```sh
     substratectl get substrate.reamde.dev/core/trigger \
       --filter '{"properties":{"source":{"exists":false}}}'
     substratectl get substrate.reamde.dev/core/recordpatchpolicy \
       --filter '{"properties":{"action":{"exists":false}}}'
     ```

  3. Delete each one. The engine never ran these rows, so deleting one changes
     no behavior:

     ```sh
     substratectl delete substrate.reamde.dev/core/trigger <id>
     substratectl delete substrate.reamde.dev/core/recordpatchpolicy <id>
     ```

     To keep a policy instead, add `action: gate` (or `allow`, or `refuse`)
     under `data.properties` in the output of `substratectl get
     substrate.reamde.dev/core/recordpatchpolicy <id> -o yaml`, and apply the
     result with `substratectl apply -f`.

  4. Restart the server. The boot upgrade runs at a repository's first open
     under a binary, so it lands at the next start.

### Fixed

* **vocabulary:** restore a tombstone in the kind's current shape ([#785](https://github.com/geoah/substrate/issues/785)) ([4e76a7c](https://github.com/geoah/substrate/commit/4e76a7cd9955f08a38c0ff94116e1e981fee4b63))
* **catalog:** reuse upgrade previews until the changelog head moves ([#786](https://github.com/geoah/substrate/issues/786)) ([ad8cc84](https://github.com/geoah/substrate/commit/ad8cc8486b553607ab21da77ea43f98014be67e3))
* **vocabulary:** require trigger.source and recordpatchpolicy.action ([#787](https://github.com/geoah/substrate/issues/787)) ([9594691](https://github.com/geoah/substrate/commit/959469138dcf92908c2212de82ce3d01de1791f8))

## [0.111.1](https://github.com/geoah/substrate/compare/v0.111.0...v0.111.1) (2026-09-29)

### Fixed

* **cli:** print apply progress to stderr during a vocabulary batch ([#780](https://github.com/geoah/substrate/issues/780)) ([9d231ee](https://github.com/geoah/substrate/commit/9d231ee2b15e96676eac55cd30e2b97aa9778ec4))
* **runner:** start a python body under a 5s floor, not its timeout ([#781](https://github.com/geoah/substrate/issues/781)) ([25991db](https://github.com/geoah/substrate/commit/25991db1aa789e7a4fdd24eadceab0caab3a33e4))
* **catalog:** offer the next shipped version over a higher stored one ([#667](https://github.com/geoah/substrate/issues/667)) ([6a2a655](https://github.com/geoah/substrate/commit/6a2a655af6ffe1dd10efbdfcfc4aeb16d43c958c))
* **engine:** count only purged rows in a GC pass ([#784](https://github.com/geoah/substrate/issues/784)) ([d62944a](https://github.com/geoah/substrate/commit/d62944ad812aec99965c64c9d5219ff6a9038a70))

## [0.111.0](https://github.com/geoah/substrate/compare/v0.110.6...v0.111.0) (2026-09-29)

### ⚠ BREAKING CHANGES

* **server:** bind 127.0.0.1 and refuse a non-loopback bind ([#778](https://github.com/geoah/substrate/issues/778)) ([513b750](https://github.com/geoah/substrate/commit/513b750985c983b0b6f98b6747f311622994e2ba))

* **Breaking:** The server listens on `127.0.0.1` and refuses a non-loopback bind
  1. Compose: with this repository's `compose.yaml`, or any compose file that
     runs `ghcr.io/geoah/substrate`, nothing. A compose file that runs an image
     of your own adds, under the substrate service's `environment:`:

     ```yaml
     SUBSTRATE_BIND_ADDRESS: 0.0.0.0
     SUBSTRATE_INSECURE_ALLOW_CLEARTEXT: "true"
     ```

  2. Kubernetes: with `ghcr.io/geoah/substrate`, nothing; the image sets both.
     A container built from an image of your own adds, under its `env:`:

     ```yaml
     - name: SUBSTRATE_BIND_ADDRESS
       value: 0.0.0.0
     - name: SUBSTRATE_INSECURE_ALLOW_CLEARTEXT
       value: "true"
     ```

  3. A bare binary behind a proxy on the same host: nothing; point the proxy at
     `127.0.0.1:8080`. Behind a proxy on another host, add to the service's
     environment the interface the proxy reaches and the escape, and keep every
     other peer off the port:

     ```
     SUBSTRATE_BIND_ADDRESS=192.0.2.10 SUBSTRATE_INSECURE_ALLOW_CLEARTEXT=true
     ```

  4. A binary that other machines reach with no TLS terminator in front is not
     a supported deployment. Put one in front
     ([TLS and the reverse proxy](docs/operations.md#tls-and-the-reverse-proxy)).

### Added

* **server:** bind 127.0.0.1 and refuse a non-loopback bind ([#778](https://github.com/geoah/substrate/issues/778)) ([513b750](https://github.com/geoah/substrate/commit/513b750985c983b0b6f98b6747f311622994e2ba))
* **agents:** gate function effects through the policy selector ([#779](https://github.com/geoah/substrate/issues/779)) ([28bd586](https://github.com/geoah/substrate/commit/28bd5861a8fcf707b184492cc2e183e4e8cd4b05))

## [0.110.6](https://github.com/geoah/substrate/compare/v0.110.5...v0.110.6) (2026-09-29)

### Fixed

* **api:** refuse unknown query parameters on a single-record GET ([#776](https://github.com/geoah/substrate/issues/776)) ([46c4d0f](https://github.com/geoah/substrate/commit/46c4d0f64d177df03a41c8764b4dc98afb6e6880))
* **providers:** name Slack's needed scope in a missing_scope refusal ([#777](https://github.com/geoah/substrate/issues/777)) ([e089c07](https://github.com/geoah/substrate/commit/e089c076a6fc8091004ed934d1d8a991396c3017))

## [0.110.5](https://github.com/geoah/substrate/compare/v0.110.4...v0.110.5) (2026-09-29)

### Fixed

* **vocabulary:** compare decimal and money bounds as declared numbers ([#772](https://github.com/geoah/substrate/issues/772)) ([1c60582](https://github.com/geoah/substrate/commit/1c6058259fe926f030793dc0a585ef6259004f0d))
* **vocabulary:** drop a state property as a confirmed lossy null step ([#771](https://github.com/geoah/substrate/issues/771)) ([33b2e39](https://github.com/geoah/substrate/commit/33b2e39ed17db2cdb36476a01727009bbf32bd2a))
* **engine:** erase a purged record's sealed rows and files ([#774](https://github.com/geoah/substrate/issues/774)) ([414e08f](https://github.com/geoah/substrate/commit/414e08f9a8544b9b555cf93d358c61093364584e))
* **server:** send security headers and no-store on credential routes ([#775](https://github.com/geoah/substrate/issues/775)) ([9b5a814](https://github.com/geoah/substrate/commit/9b5a814b3dfe534685560232d9c8be187a3157cd))

## [0.110.4](https://github.com/geoah/substrate/compare/v0.110.3...v0.110.4) (2026-09-29)

### Fixed

* **changelogfile:** verify a line without decoding it again ([#767](https://github.com/geoah/substrate/issues/767)) ([b8e6dfc](https://github.com/geoah/substrate/commit/b8e6dfcce55773cd4a824e606b64baaca890ed6e))
* **engine:** retire older parked fires when a schedule fire settles ([#768](https://github.com/geoah/substrate/issues/768)) ([94f2d7c](https://github.com/geoah/substrate/commit/94f2d7c14448b0c5639375f4a6d5dd0e9a092746))
* **engine:** apply no migration on a read-only open ([#769](https://github.com/geoah/substrate/issues/769)) ([b3ae620](https://github.com/geoah/substrate/commit/b3ae62079baed15572765f7daf08708bd9aa5c5c))
* **engine:** re-derive fts and refs for kinds a boot upgrade reshapes ([#770](https://github.com/geoah/substrate/issues/770)) ([d8195ab](https://github.com/geoah/substrate/commit/d8195abe4eb989c9cde78db31b8f00f09635f077))

## [0.110.3](https://github.com/geoah/substrate/compare/v0.110.2...v0.110.3) (2026-09-29)

### Fixed

* **engine:** re-derive the search index in the background after open ([#765](https://github.com/geoah/substrate/issues/765)) ([be4ee9b](https://github.com/geoah/substrate/commit/be4ee9ba1d0a2a885c36e586dab348c9b1f700bd))
* **engine:** record a paged drain's cursor by hash on each page entry ([#766](https://github.com/geoah/substrate/issues/766)) ([f113400](https://github.com/geoah/substrate/commit/f1134003051867da320ce64017206e46ba593029))

## [0.110.2](https://github.com/geoah/substrate/compare/v0.110.1...v0.110.2) (2026-09-29)

### Fixed

* **engine:** refuse a blob read whose bytes do not hash to the digest ([#763](https://github.com/geoah/substrate/issues/763)) ([06f1892](https://github.com/geoah/substrate/commit/06f1892e6293ee8d1e62f6f867bc10f64065c821))
* **engine:** stop a client disconnect from latching the repository ([#764](https://github.com/geoah/substrate/issues/764)) ([2485563](https://github.com/geoah/substrate/commit/2485563a9924841a9f6f527b687f4774d961e8cd))

## [0.110.1](https://github.com/geoah/substrate/compare/v0.110.0...v0.110.1) (2026-09-29)

### Fixed

* **engine:** reuse the boot check's segment digests at first open ([#762](https://github.com/geoah/substrate/issues/762)) ([63ebba8](https://github.com/geoah/substrate/commit/63ebba87472da6640871714c98845ce0708b11b9))

## [0.110.0](https://github.com/geoah/substrate/compare/v0.109.0...v0.110.0) (2026-09-29)

### Added

* **server:** add SUBSTRATE_TRIGGER_INTERVAL for the dispatcher tick ([#758](https://github.com/geoah/substrate/issues/758)) ([8dd2ad7](https://github.com/geoah/substrate/commit/8dd2ad77e0107d373df89602e45208c27379bd2b))

## [0.109.0](https://github.com/geoah/substrate/compare/v0.108.0...v0.109.0) (2026-09-28)

### Added

* **vocabulary:** add a money property type ([#751](https://github.com/geoah/substrate/issues/751)) ([cf45a78](https://github.com/geoah/substrate/commit/cf45a786612942cac539fa32eb5766f8f3321df5))

## [0.108.0](https://github.com/geoah/substrate/compare/v0.107.3...v0.108.0) (2026-09-28)

### Added

* **vocabulary:** let an agent declare its purpose ([f0fa95b](https://github.com/geoah/substrate/commit/f0fa95b656ef5c8f58d8a4c76cacabe9cd414b5e))
* **console:** list primary agents and put the rest behind show more ([e8942ff](https://github.com/geoah/substrate/commit/e8942ff891913fcc8b04eb741cc68ca48a7d218d))
* **agents:** compact long thread histories into a summary message ([#748](https://github.com/geoah/substrate/issues/748)) ([4061842](https://github.com/geoah/substrate/commit/40618422da560d8c67ea047098aebcd97a1b81b8))

### Fixed

* **api:** ask proxies not to buffer the chat and watch streams ([5f7ccda](https://github.com/geoah/substrate/commit/5f7ccda5e68889d7b7a2bc2e926c8a736eab08b9))
* **console:** show what each agent tool call returned when opened ([8e2f59c](https://github.com/geoah/substrate/commit/8e2f59c1123e46724a4bd9e0a15932bed04eb8c1))
* **agents:** skip internal kinds in a search that names none ([96be649](https://github.com/geoah/substrate/commit/96be6499a6d4f5a6b4765ede0ce9254c56d97871))
* **engine:** read the text and timestamp indexes under RLS ([#750](https://github.com/geoah/substrate/issues/750)) ([08ba84e](https://github.com/geoah/substrate/commit/08ba84e4e400d3513ea7e78d60900649a4733e1e))
* **cli:** apply a partial declaration over the stored one ([e1c59bf](https://github.com/geoah/substrate/commit/e1c59bf79d485e3a7849ff982d9141ba0a6ff1ea))
* **console:** search primary kinds alone in ⌘K and the @ picker ([#756](https://github.com/geoah/substrate/issues/756)) ([58f9ea2](https://github.com/geoah/substrate/commit/58f9ea2465c3ff7987ab1bdf8442b48d80acb483))

## [0.107.3](https://github.com/geoah/substrate/compare/v0.107.2...v0.107.3) (2026-09-28)

### Fixed

* **operator:** read each segment once in verify, rebuild and import ([#747](https://github.com/geoah/substrate/issues/747)) ([bc89daf](https://github.com/geoah/substrate/commit/bc89dafc9c88bf766e7291296114de0581f852c0))

## [0.107.2](https://github.com/geoah/substrate/compare/v0.107.1...v0.107.2) (2026-09-28)

### Fixed

* **slack:** reuse one HTTPS connection across a drain ([#744](https://github.com/geoah/substrate/issues/744)) ([72f974a](https://github.com/geoah/substrate/commit/72f974ab769992b6e094bbedcde635a506a50ccd))

## [0.107.1](https://github.com/geoah/substrate/compare/v0.107.0...v0.107.1) (2026-09-28)

### Fixed

* **sync:** clear syncError when a scheduled run ends ok ([#741](https://github.com/geoah/substrate/issues/741)) ([2b919a0](https://github.com/geoah/substrate/commit/2b919a014fe01b540e04e5f8ed7eb5d12c1823d3))
* **agents:** settle a thread whose run died in a live process ([#742](https://github.com/geoah/substrate/issues/742)) ([56d63dc](https://github.com/geoah/substrate/commit/56d63dcda7958a3aba0eaba0dbf0fefa5333a7f3))
* **providers:** describe syncError as cleared by a good run ([#743](https://github.com/geoah/substrate/issues/743)) ([24375e7](https://github.com/geoah/substrate/commit/24375e77be4e05d636da47e0697700a6f49e0145))

## [0.107.0](https://github.com/geoah/substrate/compare/v0.106.1...v0.107.0) (2026-09-28)

### Added

* **console:** edit markdown properties as documents with record links ([#737](https://github.com/geoah/substrate/issues/737)) ([03597c0](https://github.com/geoah/substrate/commit/03597c0a91a024d820e7d2a68e6fb7ae4a22c860))

## [0.106.1](https://github.com/geoah/substrate/compare/v0.106.0...v0.106.1) (2026-09-28)

### Fixed

* **google:** log why a Drive plan failed ([#723](https://github.com/geoah/substrate/issues/723)) ([d904b3e](https://github.com/geoah/substrate/commit/d904b3ec1c8a6d7ad1fa21ffe59e68e9651a903d))
* **api:** stop logging client disconnects as errors, name the route ([#724](https://github.com/geoah/substrate/issues/724)) ([3f51bf8](https://github.com/geoah/substrate/commit/3f51bf8bbb80f3c2a9e37020242cba0cc4c66298))
* **sync:** stop stamping other packages' runs on sync accounts ([#725](https://github.com/geoah/substrate/issues/725)) ([61f2cd7](https://github.com/geoah/substrate/commit/61f2cd7ff3eb16f3a08654fa0c6e0a852e207e42))
* **sync:** clear syncError after a good run or a reconnect ([#726](https://github.com/geoah/substrate/issues/726)) ([2fcadbf](https://github.com/geoah/substrate/commit/2fcadbfe40652237834feb7abb81917729e2476e))
* **sync:** count parked schedule runs and return the latest reason ([#728](https://github.com/geoah/substrate/issues/728)) ([c694c1b](https://github.com/geoah/substrate/commit/c694c1bf49d07479653ceb7d56de11c7d9433642))
* **oauth:** store why a token refresh failed on the account ([#727](https://github.com/geoah/substrate/issues/727)) ([fe61a5b](https://github.com/geoah/substrate/commit/fe61a5b2a07e33773d2f739a83fb4686eff1f108))
* **github:** resume the pull request walk where the last run stopped ([#729](https://github.com/geoah/substrate/issues/729)) ([669ba85](https://github.com/geoah/substrate/commit/669ba8524389e589dfcc9a0659a82895e3166477))
* **agents:** settle threads a restart left running ([#730](https://github.com/geoah/substrate/issues/730)) ([2b0685e](https://github.com/geoah/substrate/commit/2b0685ea397ab60914af7b037b8985f075d6e4d9))
* **slack:** skip refused channels and items on later runs ([#731](https://github.com/geoah/substrate/issues/731)) ([bda093b](https://github.com/geoah/substrate/commit/bda093bc2f9185597aa73d51eef4c6aff1eaa9f5))
* **console:** show permission globs as patterns, not records ([#734](https://github.com/geoah/substrate/issues/734)) ([e1191ae](https://github.com/geoah/substrate/commit/e1191ae051349db2d94cd4e649d20645418c0ba7))
* **console:** let the owner change an agent's provider ([#735](https://github.com/geoah/substrate/issues/735)) ([34686c6](https://github.com/geoah/substrate/commit/34686c660a018936151a65043ad1a45e2a02b398))
* **console:** show an agent's package as read-only ([#736](https://github.com/geoah/substrate/issues/736)) ([2c72481](https://github.com/geoah/substrate/commit/2c724810841f7d1d2f2d06ed7c17b2549efcbca1))

## [0.106.0](https://github.com/geoah/substrate/compare/v0.105.0...v0.106.0) (2026-09-27)

### Added

* **skills:** add the substrate-runbook-upgrade agent skill ([#722](https://github.com/geoah/substrate/issues/722)) ([f2dad01](https://github.com/geoah/substrate/commit/f2dad0177581a32302707779a3382bd66cce04e0))

## [0.105.0](https://github.com/geoah/substrate/compare/v0.104.3...v0.105.0) (2026-09-27)

### ⚠ BREAKING CHANGES

* **console:** redesign the console around your data, providers, agents and tools ([#648](https://github.com/geoah/substrate/issues/648)) ([9f7d300](https://github.com/geoah/substrate/commit/9f7d3006a4f071387db3a11bad3844172f511dd7))

* **Breaking:** A kind declares its purpose, and an older binary cannot read one that does
  1. Operators: upgrade every server that opens a repository before any of
     them boots this release, and do not roll back past it afterwards.
  2. Authors: add `purpose: supporting` to a kind a person would not browse
     as its own collection (a sync state, a cursor, a join row), and
     `purpose: internal` to machinery. Leave the key off a kind that is a
     thing a person keeps.
  3. Accept the upgrades offered for shipped providers and samples.

### Added

* **console:** redesign the console around your data, providers, agents and tools ([#648](https://github.com/geoah/substrate/issues/648)) ([9f7d300](https://github.com/geoah/substrate/commit/9f7d3006a4f071387db3a11bad3844172f511dd7))

## [0.104.3](https://github.com/geoah/substrate/compare/v0.104.2...v0.104.3) (2026-09-27)

### Fixed

* **slack:** read a day behind the history cursor to find first replies ([#717](https://github.com/geoah/substrate/issues/717)) ([1f94311](https://github.com/geoah/substrate/commit/1f943116f8c849ee9bf8d13a1f4605a2c0a86bb3))

## [0.104.2](https://github.com/geoah/substrate/compare/v0.104.1...v0.104.2) (2026-09-27)

### Fixed

* **github:** find pull requests the owner reviewed ([#715](https://github.com/geoah/substrate/issues/715)) ([956cf6a](https://github.com/geoah/substrate/commit/956cf6a56aef374deb3532e6ec00e26d120d0077))

## [0.104.1](https://github.com/geoah/substrate/compare/v0.104.0...v0.104.1) (2026-09-27)

### Fixed

* **vocabulary:** refuse an enum argument outside its values ([#714](https://github.com/geoah/substrate/issues/714)) ([b8bebd4](https://github.com/geoah/substrate/commit/b8bebd4762489b10ef75646d9e7819cf5a24c7c6))

## [0.104.0](https://github.com/geoah/substrate/compare/v0.103.0...v0.104.0) (2026-09-27)

### Added

* **engine:** let a function body run an agent it grants ([#692](https://github.com/geoah/substrate/issues/692)) ([e4a1155](https://github.com/geoah/substrate/commit/e4a1155b337999ef8a6f8524a1e122e55fee3b36))

## [0.103.0](https://github.com/geoah/substrate/compare/v0.102.0...v0.103.0) (2026-09-27)

### Added

* **engine:** write a triggerrun row per networked direct call ([#688](https://github.com/geoah/substrate/issues/688)) ([eb8e8d9](https://github.com/geoah/substrate/commit/eb8e8d9d156c898719d6345e13a3ef4fe04d2da8))
* **api:** return run summaries from the changes read with runs=1 ([#704](https://github.com/geoah/substrate/issues/704)) ([7de679a](https://github.com/geoah/substrate/commit/7de679a9eabd8266590ea1e629f4f4397b3105ac))
* **engine:** collect a record on `DELETE ?purge=true` ([#695](https://github.com/geoah/substrate/issues/695)) ([0087921](https://github.com/geoah/substrate/commit/0087921f7b041b8ec9a95b07103a55008d193d6c))

### Fixed

* **engine:** store a mapped mirror reference as its subject, once ([#690](https://github.com/geoah/substrate/issues/690)) ([f606839](https://github.com/geoah/substrate/commit/f606839eb6f21edd5b04aa34cc078bc32db72a6f))
* **engine:** read only a record trigger's kinds from the changelog ([#699](https://github.com/geoah/substrate/issues/699)) ([98e93cc](https://github.com/geoah/substrate/commit/98e93ccd979a46d16e22dac785d341c5b601d175))

## [0.102.0](https://github.com/geoah/substrate/compare/v0.101.0...v0.102.0) (2026-09-27)

### Added

* **providers:** ship Slack, Beeper and GitHub write functions ([#703](https://github.com/geoah/substrate/issues/703)) ([e942967](https://github.com/geoah/substrate/commit/e942967a1cb5fc1c4e62f4eb7faa8085b4393e7b))
* **engine:** project only the sources a recordmapping's where covers ([#687](https://github.com/geoah/substrate/issues/687)) ([0d0e049](https://github.com/geoah/substrate/commit/0d0e049245d13be15ffadfa5ac32a3ab2108f50a))

## [0.101.0](https://github.com/geoah/substrate/compare/v0.100.0...v0.101.0) (2026-09-27)

### ⚠ BREAKING CHANGES

* **engine:** compute occurrences in function and agent window lists ([#689](https://github.com/geoah/substrate/issues/689)) ([f4b9589](https://github.com/geoah/substrate/commit/f4b958972992e1f424bff3747f99ee2d00c7dda9))

* **Breaking:** A function's `host.records.list` and an agent's `query` bounded on `at` compute occurrences
  1. Delete any RRULE expansion a body runs over a two-sided `at` list, or it
     will see each occurrence twice.
  2. Treat a `computed: true` row as read-only. Skip it when writing back
     what you listed, or write the series under its own id. A patch at a
     computed id fails with `not found`, and a put at one creates a new
     record (an override where the kind binds `override`), so put at a
     computed id only to materialize that one occurrence on purpose.
  3. Read series rows themselves with a one-sided `at` bound or by `ids`.
  4. Drop an `order` other than `at` from such a list, and page it with
     `after` instead of `offset`.
  5. A paged body whose stored continuation holds a list cursor from before
     the upgrade gets `bad cursor: not a window cursor`; restart that walk
     from the first page.
  6. Lists bounded on one end of `at`, or not on `at` at all, are unchanged.

### Added

* **engine:** pass a schedule trigger's arguments to its function ([#691](https://github.com/geoah/substrate/issues/691)) ([d3b7388](https://github.com/geoah/substrate/commit/d3b73880803c17b96b36cfc4c329b48051a71e1a))
* **engine:** match a probe in any case with fold: case ([#694](https://github.com/geoah/substrate/issues/694)) ([286ef71](https://github.com/geoah/substrate/commit/286ef71ec0c203c4edb3c5d7ed353a5e79cd89d5))
* **engine:** compute occurrences in function and agent window lists ([#689](https://github.com/geoah/substrate/issues/689)) ([f4b9589](https://github.com/geoah/substrate/commit/f4b958972992e1f424bff3747f99ee2d00c7dda9))
* **vocabulary:** let a kind declare its display label ([#707](https://github.com/geoah/substrate/issues/707)) ([567611e](https://github.com/geoah/substrate/commit/567611ef06f311acdf45c40ea227d24d8bd7ea90))

### Fixed

* **engine:** release an actor's holds when it is declared machine ([#696](https://github.com/geoah/substrate/issues/696)) ([871628c](https://github.com/geoah/substrate/commit/871628cbabf91e5319f9856112eda4afd32e1100))
* **providers:** fire sync now until the request is acknowledged ([#713](https://github.com/geoah/substrate/issues/713)) ([39d33ba](https://github.com/geoah/substrate/commit/39d33ba568777d784514d47627cdfdda2006239c))

## [0.100.0](https://github.com/geoah/substrate/compare/v0.99.0...v0.100.0) (2026-09-26)

### Added

* **engine:** let the owner adjust a change request on accept ([#706](https://github.com/geoah/substrate/issues/706)) ([85b3022](https://github.com/geoah/substrate/commit/85b30227f329c5ab802b31f814aba7166f3aeae2))

## [0.99.0](https://github.com/geoah/substrate/compare/v0.98.0...v0.99.0) (2026-09-26)

### Added

* **engine:** record the actor that first declares a package ([#705](https://github.com/geoah/substrate/issues/705)) ([0dc7bf3](https://github.com/geoah/substrate/commit/0dc7bf3d008d6d59f9f5815865bf1b41da734732))

## [0.98.0](https://github.com/geoah/substrate/compare/v0.97.1...v0.98.0) (2026-09-26)

### Added

* **engine:** let an allow policy lift the gate it names ([#702](https://github.com/geoah/substrate/issues/702)) ([e6f4695](https://github.com/geoah/substrate/commit/e6f46954b8dc7c4c7a7e2a0496237003590838ad))

## [0.97.1](https://github.com/geoah/substrate/compare/v0.97.0...v0.97.1) (2026-09-26)

### Fixed

* **engine:** link existing sources when a mapping is applied ([#697](https://github.com/geoah/substrate/issues/697)) ([f333f35](https://github.com/geoah/substrate/commit/f333f350f83557d1c8a63c978b4c221684326bff))

## [0.97.0](https://github.com/geoah/substrate/compare/v0.96.5...v0.97.0) (2026-09-26)

### Added

* **vocabulary:** let apply hold back mappings with no provider ([#693](https://github.com/geoah/substrate/issues/693)) ([9e93855](https://github.com/geoah/substrate/commit/9e938558af5ea86a401a3b7b4cb3a1cdbcf0b916))

### Fixed

* **engine:** render state, instant and body tokens in a displayTemplate ([#683](https://github.com/geoah/substrate/issues/683)) ([11bc7c0](https://github.com/geoah/substrate/commit/11bc7c05f33b351b9de3c953ccab68937bf9645c))
* **dev:** wait out a slow boot import instead of killing it ([#698](https://github.com/geoah/substrate/issues/698)) ([dc8220b](https://github.com/geoah/substrate/commit/dc8220bfed0bc03491fd84591328fa6a607c6ff7))

## [0.96.5](https://github.com/geoah/substrate/compare/v0.96.4...v0.96.5) (2026-09-26)

### Fixed

* **engine:** share one capped Postgres pool across all repositories ([#664](https://github.com/geoah/substrate/issues/664)) ([8b77be3](https://github.com/geoah/substrate/commit/8b77be3c3ab3cee94b2ba35ac604d0a753548d1d))

## [0.96.4](https://github.com/geoah/substrate/compare/v0.96.3...v0.96.4) (2026-09-26)

### Fixed

* **engine:** confirm a lossy apply while unrelated records are written ([#665](https://github.com/geoah/substrate/issues/665)) ([87f0c12](https://github.com/geoah/substrate/commit/87f0c12abb9f71a2483e3d771f40ccf718a55bd4))

## [0.96.3](https://github.com/geoah/substrate/compare/v0.96.2...v0.96.3) (2026-09-26)

### Fixed

* **catalog:** keep versions when an unchanged closure is reinstalled ([#666](https://github.com/geoah/substrate/issues/666)) ([0fa83f1](https://github.com/geoah/substrate/commit/0fa83f13550e6eb0fd221137133f15ca34d2060f))

## [0.96.2](https://github.com/geoah/substrate/compare/v0.96.1...v0.96.2) (2026-09-26)

### Fixed

* **engine:** dispatch each repository's triggers in its own lane ([#662](https://github.com/geoah/substrate/issues/662)) ([cebc1f4](https://github.com/geoah/substrate/commit/cebc1f4835d1d0bd8627839f77e66dd18f100e87))
* **engine:** cap each trigger's share of a dispatcher pass ([#663](https://github.com/geoah/substrate/issues/663)) ([3978cf7](https://github.com/geoah/substrate/commit/3978cf78d209935e277b94316fee23f50f7f73e6))

## [0.96.1](https://github.com/geoah/substrate/compare/v0.96.0...v0.96.1) (2026-09-26)

### Fixed

* **image:** ship the static upstream uv instead of Alpine's ([#660](https://github.com/geoah/substrate/issues/660)) ([c5f3b5a](https://github.com/geoah/substrate/commit/c5f3b5aa51baa2544d587d6a18b7d2739eea81db))
* **engine:** answer not found for a patch onto a tombstone ([#661](https://github.com/geoah/substrate/issues/661)) ([a6cde0b](https://github.com/geoah/substrate/commit/a6cde0b461dc97f157be4c2b9b8ee3f611575a72))

## [0.96.0](https://github.com/geoah/substrate/compare/v0.95.2...v0.96.0) (2026-09-26)

### Fixed

* **cli:** say search --kinds takes full kind references ([#656](https://github.com/geoah/substrate/issues/656)) ([efffad9](https://github.com/geoah/substrate/commit/efffad9456207f946c6422afb1f2dd6345733e46))
* **release:** run the release task under sh, and read breaks the way svu does ([#658](https://github.com/geoah/substrate/issues/658)) ([b931036](https://github.com/geoah/substrate/commit/b9310367ef8ff95ef8f6b8263c032e21a73680cd))

## [0.95.2](https://github.com/geoah/substrate/compare/v0.95.1...v0.95.2) (2026-09-26)

### Fixed

* **slack:** pull new history before resuming the backlog walk ([#654](https://github.com/geoah/substrate/issues/654)) ([1be9e23](https://github.com/geoah/substrate/commit/1be9e23e9e7b7198322356a53c672d98be1defe3))

## [0.95.1](https://github.com/geoah/substrate/compare/v0.95.0...v0.95.1) (2026-09-26)

### Fixed

* **github:** clear a lifted org from syncSkipped when dropping cursors ([#652](https://github.com/geoah/substrate/issues/652)) ([2453ef3](https://github.com/geoah/substrate/commit/2453ef3c21fcfbaed4b173db9c867b3b60c2e1a5))
* **google:** give every due Gmail account a share of each sync run ([#653](https://github.com/geoah/substrate/issues/653)) ([20c23cb](https://github.com/geoah/substrate/commit/20c23cb345c468335423c0f9462e8148d1e83773))

## [0.95.0](https://github.com/geoah/substrate/compare/v0.94.1...v0.95.0) (2026-09-25)

### Added

* **engine:** add onAmbiguous and withhold probed values others hold ([#631](https://github.com/geoah/substrate/issues/631)) ([da41d5e](https://github.com/geoah/substrate/commit/da41d5e1bbac01b8a66eeca646a4979de9599c57))

## [0.94.1](https://github.com/geoah/substrate/compare/v0.94.0...v0.94.1) (2026-09-25)

### Fixed

* **engine:** a scalar reference filter is one indexed equality, and every scalar reference gets its index ([#628](https://github.com/geoah/substrate/issues/628)) ([8aba124](https://github.com/geoah/substrate/commit/8aba12458a40c9bd5288d2c21ac6ef4243b8a975))

## [0.94.0](https://github.com/geoah/substrate/compare/v0.93.1...v0.94.0) (2026-09-25)

### ⚠ BREAKING CHANGES

* **Breaking:** A retry of a parked delivery that fails again answers `409` `parked`, not `500`
  1. Treat `409` `parked` from the retry route as "the delivery still fails":
     fix the callable, then retry or forget the row
     (`DELETE …/trigger/{id}/parked/{fid}`).
  2. Stop treating a `500` from this route as the failed-again outcome; a
     `500` now means a server fault.

### Added

* **metrics:** prometheus exposition at /metrics behind SUBSTRATE_METRICS ([#630](https://github.com/geoah/substrate/issues/630)) ([b90a07f](https://github.com/geoah/substrate/commit/b90a07f98bdfa8826ddc136d1294508ae4563457))

### Fixed

* **engine:** bind kind/id/actor lists as text[] and filter with = ANY instead of a jsonb_array_elements_text semi-join ([#596](https://github.com/geoah/substrate/issues/596)) ([6e5ee3a](https://github.com/geoah/substrate/commit/6e5ee3a74ee6f6eb36f647965c93bf858b2f7f1a))
* **engine:** a retry of a parked delivery that fails again answers 409 parked, not 500 ([#629](https://github.com/geoah/substrate/issues/629)) ([8b7043e](https://github.com/geoah/substrate/commit/8b7043ea989fddc856784fccda38c8e12566427c))

## [0.93.1](https://github.com/geoah/substrate/compare/v0.93.0...v0.93.1) (2026-09-24)

### Fixed

* **google:** a split series keeps one row per occurrence ([#626](https://github.com/geoah/substrate/issues/626)) ([970e7ae](https://github.com/geoah/substrate/commit/970e7ae92b01cf467136121590f80b80f3d76260))

## [0.93.0](https://github.com/geoah/substrate/compare/v0.92.1...v0.93.0) (2026-09-24)

### ⚠ BREAKING CHANGES

* **oauth:** refuse a bare account id on oauth/start ([0c02ddd](https://github.com/geoah/substrate/commit/0c02ddddbc7a9ab0f01162d7386280b3734cd22f))

* **Breaking:** `oauth/start` refuses a bare account id
  1. Send `record` as the full path:
     `{"record": "providers.substrate.reamde.dev/google/account/owner"}`.
  2. Pass the full path to `substratectl bundle connect`:
     `substratectl bundle connect providers.substrate.reamde.dev/google/account/owner`.
  3. If you listen for the `substrate-oauth` message or read `?connected=`,
     expect the full path there.
  4. Restart any consent that was in progress during the upgrade.

### Added

* **oauth:** refuse a bare account id on oauth/start ([0c02ddd](https://github.com/geoah/substrate/commit/0c02ddddbc7a9ab0f01162d7386280b3734cd22f))

## [0.92.1](https://github.com/geoah/substrate/compare/v0.92.0...v0.92.1) (2026-09-24)

### Fixed

* **console:** resolve a reference pin by its full identity only ([6dd5368](https://github.com/geoah/substrate/commit/6dd5368f82861c69a1ec9ed3b4816316c83a18e9))
* **engine:** qualify bare kinds in stored trigger and policy selectors ([7290771](https://github.com/geoah/substrate/commit/7290771605b1bd764b947022b3aa89b6c0603db3))

## [0.92.0](https://github.com/geoah/substrate/compare/v0.91.0...v0.92.0) (2026-09-24)

### ⚠ BREAKING CHANGES

* refuse a bare kind, trait or callable name on every surface ([1ae09f5](https://github.com/geoah/substrate/commit/1ae09f5c3c1b9c789c67944250363995f2eece7e))

* **Breaking:** A bare kind, trait, function or agent name is refused on every surface
  1. Upgrade to v0.92.1 or later, not v0.92.0. On v0.92.0 a stored trigger
     with a bare `source.record.kinds` entry is skipped and a stored policy
     with a bare `selector.kinds` entry gates nothing; repository migration
     `0002_qualify_bare_selector_kinds` in v0.92.1 rewrites both at first open.
  2. Replace every bare kind, trait, function and agent name in scripts,
     function bodies and agent tool calls with the full spelling the refusal
     lists. `substratectl kinds` prints every kind.
  3. Drop `--package` from `substratectl` invocations and pass the full kind.
  4. Treat `422` `validation` on the records route as a spelling error, not a
     missing kind.

### Added

* refuse a bare kind, trait or callable name on every surface ([1ae09f5](https://github.com/geoah/substrate/commit/1ae09f5c3c1b9c789c67944250363995f2eece7e))

## [0.91.0](https://github.com/geoah/substrate/compare/v0.90.0...v0.91.0) (2026-09-24)

### ⚠ BREAKING CHANGES

* **vocabulary:** refuse a bare kind or trait name in a declaration ([e3af50b](https://github.com/geoah/substrate/commit/e3af50b41c1eff59a4a615a87c334777d7612446))

* **Breaking:** A declaration naming a kind or trait by a bare word is refused
  1. Operators: nothing. The migration runs at boot.
  2. Authors: in every document you apply, replace each bare word in `kind:`,
     `trait:`, `traits:`, `writes` and `reads.kinds` with the full spelling the
     refusal lists. `substratectl kinds` prints every installed kind.
  3. Accept the upgrades offered for shipped providers and samples; their
     package versions were bumped for this change.

### Added

* **console:** filter a reference by picking its referents ([#612](https://github.com/geoah/substrate/issues/612)) ([10ee9b5](https://github.com/geoah/substrate/commit/10ee9b561b50183e373ddb4594b3f9466119b7f3))
* **vocabulary:** refuse a bare kind or trait name in a declaration ([e3af50b](https://github.com/geoah/substrate/commit/e3af50b41c1eff59a4a615a87c334777d7612446))

### Fixed

* **console:** list every problem of a refused import on its own line ([59d0913](https://github.com/geoah/substrate/commit/59d09137f9bf9c53952dc82fdb845f6eaadd3158))

## [0.90.0](https://github.com/geoah/substrate/compare/v0.89.1...v0.90.0) (2026-09-23)

### Added

* **console:** walk a first-time user through connecting a provider account ([#610](https://github.com/geoah/substrate/issues/610)) ([f5ac583](https://github.com/geoah/substrate/commit/f5ac58349dda23da790c6d535822a1dc1db572b7))

### Fixed

* **console:** a provider without an account kind offers nothing to add, and the Registry warns on a missing token ([#611](https://github.com/geoah/substrate/issues/611)) ([2c72f58](https://github.com/geoah/substrate/commit/2c72f58f5f4aa643c6b358b8dd033027c30294de))

## [0.89.1](https://github.com/geoah/substrate/compare/v0.89.0...v0.89.1) (2026-09-22)

### Fixed

* **engine:** name the temporal binding in the unbound dueAt refusal ([#608](https://github.com/geoah/substrate/issues/608)) ([99d5b09](https://github.com/geoah/substrate/commit/99d5b09fc9cfb3b8dedfc5dc291bad908d8528ec))

## [0.89.0](https://github.com/geoah/substrate/compare/v0.88.0...v0.89.0) (2026-09-22)

### Added

* **compose:** pass SUBSTRATE_CONSOLE_URL through ([#607](https://github.com/geoah/substrate/issues/607)) ([e3d1066](https://github.com/geoah/substrate/commit/e3d10669ed5977599b21676352e805b04d9cef28))

## [0.88.0](https://github.com/geoah/substrate/compare/v0.87.0...v0.88.0) (2026-09-22)

### ⚠ BREAKING CHANGES

* **Breaking:** Six provider bundles are replaced with reshaped versions that rename kinds and functions
  1. Run `substratectl catalog` to preview each provider's upgrade. An upgrade
     that drops a kind with live rows is refused with
     `kind <ref> has <n> live records: delete or migrate them first`.
  2. Delete those rows, or run `substratectl bundle disable <id>` and
     `substratectl bundle purge <id> --yes`, which also deletes the accounts.
     The next sync writes the new kinds.
  3. Upgrade with `substratectl install providers.substrate.reamde.dev/<name>`,
     and reconnect any purged account.
  4. Import the `people` and `tasks` samples again so their mappings read the
     new kinds.
  5. Rewrite clients against the new names.

### Added

* **providers:** ship the seven mneme-tested bundles and their e2e suite ([#606](https://github.com/geoah/substrate/issues/606)) ([862094e](https://github.com/geoah/substrate/commit/862094e6e4e58dee3b8603314786d499a2e8f583))

## [0.87.0](https://github.com/geoah/substrate/compare/v0.86.0...v0.87.0) (2026-09-22)

### Added

* **console:** nest a kind's records under their parent reference ([53758d3](https://github.com/geoah/substrate/commit/53758d308703b889e1803cfe0bfef85f1907bfd1))

### Fixed

* **release:** create /var/lib/substrate and /keys in the published image ([#602](https://github.com/geoah/substrate/issues/602)) ([45f6028](https://github.com/geoah/substrate/commit/45f6028d466dfd0629519bef340f579d2fea4d61))
* **engine:** a put that resurrects a tombstone may name its state ([#604](https://github.com/geoah/substrate/issues/604)) ([9a91b44](https://github.com/geoah/substrate/commit/9a91b447e0818c9c7cd211991e44cd537786f051))

## [0.86.0](https://github.com/geoah/substrate/compare/v0.85.0...v0.86.0) (2026-09-22)

### ⚠ BREAKING CHANGES

* **webhooks:** a webhook trigger declares the headers its callable reads ([#601](https://github.com/geoah/substrate/issues/601)) ([c342277](https://github.com/geoah/substrate/commit/c342277f63c0a44d51c08e1e9a72cb004c2d4aa0))

* **Breaking:** A webhook fire carries only the headers its trigger lists in `source.webhook.headers`
  1. List the triggers: `substratectl get substrate.reamde.dev/core/trigger -o yaml`.
  2. For each record with `source.webhook`, find the headers its callable reads
     and add them under `source.webhook.headers`.
  3. Apply each edited record with `substratectl apply -f <file>`.
  4. For a trigger shipped by a sample (the Pebble sample declares its own
     eight names), re-importing the sample writes the list, but it discards a
     hand-set `key`, so set `key` again afterwards.

### Added

* **webhooks:** keep the Pebble Index app's headers; the sample reads its real contract ([#599](https://github.com/geoah/substrate/issues/599)) ([659b059](https://github.com/geoah/substrate/commit/659b059547cd8d5062d7cf0ab6bce46efde0c0b8))
* **webhooks:** a webhook trigger declares the headers its callable reads ([#601](https://github.com/geoah/substrate/issues/601)) ([c342277](https://github.com/geoah/substrate/commit/c342277f63c0a44d51c08e1e9a72cb004c2d4aa0))

## [0.85.0](https://github.com/geoah/substrate/compare/v0.84.0...v0.85.0) (2026-09-19)

### ⚠ BREAKING CHANGES

* **Breaking:** Provider mirror kinds stop declaring subject slots; the `recordmapping` adds them
  1. Read the hidden-address assignee from `assigneeUser` on `linear/issue`.
     v0.88.0 reshapes the Linear bundle again (see
     its note).
  2. Authors: stop declaring a `subject: true` reference on a source kind; the
     mapping adds it. A source kind that still declares one keeps working.
  3. To remove a mapping, delete the records linking through it first.

* **Breaking:** A mapping source with several candidates, or nothing to offer, is left unlinked
  1. Treat an empty subject slot on a mapping source as a normal state, not an
     error.
  2. On v0.95.0 or later, list waiting sources with `--ambiguous` and merge the
     candidates they name.
  3. To keep the old behavior for one mapping, set `onAmbiguous: mint` on it
     (v0.95.0 or later).

### Added

* **console:** a record's Provenance tab groups its sources by mapping and lets the owner pick a value, and propertyMeta names the source record behind each manager and alternative (record 0094) ([#594](https://github.com/geoah/substrate/issues/594)) ([c7479ea](https://github.com/geoah/substrate/commit/c7479eabfa5bf034433075b4288879254abbca69))

## [0.84.0](https://github.com/geoah/substrate/compare/v0.83.0...v0.84.0) (2026-09-19)

### ⚠ BREAKING CHANGES

* **Breaking:** The ranked read `q` parses the search grammar and refuses a query with no word
  1. Stop sending a `q` that is only stars, quotes or dashes; treat a `422`
     there as an empty query.
  2. Expect `lay*` to match words starting with `lay`, where the star used to
     be ignored.
  3. Quote a phrase you meant literally; other punctuation no longer splits a
     word.

### Added

* **search:** one search grammar filters, matches and ranks, with a Search page and a table search box ([#590](https://github.com/geoah/substrate/issues/590)) ([fbd2688](https://github.com/geoah/substrate/commit/fbd26882475a31c7e92b19e2fb458eb0770bba13))
* **api:** a records list pages by offset, and the console browse numbers its pages ([#591](https://github.com/geoah/substrate/issues/591)) ([36974a5](https://github.com/geoah/substrate/commit/36974a57d7349e4966c0085a0131581d5f7a60d7))
* **sync:** a core sync trait the dispatcher stamps, a sync status read, and the console's Connections page ([#592](https://github.com/geoah/substrate/issues/592)) ([fe3cfec](https://github.com/geoah/substrate/commit/fe3cfec1a17e3d92bd21a2996c56b032173dea4a))

## [0.83.0](https://github.com/geoah/substrate/compare/v0.82.0...v0.83.0) (2026-09-18)

### Added

* **console:** revamp record views and persist navigation preferences ([#589](https://github.com/geoah/substrate/issues/589)) ([279ffcc](https://github.com/geoah/substrate/commit/279ffcc838426f56e12a65f6c33a8cba7401a2b0))

## [0.82.0](https://github.com/geoah/substrate/compare/v0.81.0...v0.82.0) (2026-09-15)

### ⚠ BREAKING CHANGES

* **dev:** the dev database is per tree, and a second writer of a repository is refused at open ([#567](https://github.com/geoah/substrate/issues/567)) ([f2213cb](https://github.com/geoah/substrate/commit/f2213cbddc6b7086bac3a361b80a18bfb9769f44))

* **Breaking:** A second server on one database does not boot: each repository has one writer lease
  1. Run one server per database, and roll out so the old server stops
     before the new one starts (on Kubernetes, the `Recreate` strategy).
  2. If a server refuses to boot with no other server running, find the
     holder in `pg_locks` with the query in `docs/operations.md` and end it
     with `pg_terminate_backend(pid)`.
  3. Stop the server before an operator command that writes, such as
     `substratectl --dsn … user reset`. It is refused while the server holds
     the lease, even when run against a data root of its own.
  4. Contributors: `mise run dev:stop` no longer stops Postgres, each tree gets
     its own database `substrate_<tree directory name>`, and `dev:wipe:all`
     removes the shared container.

### Added

* **dev:** the dev database is per tree, and a second writer of a repository is refused at open ([#567](https://github.com/geoah/substrate/issues/567)) ([f2213cb](https://github.com/geoah/substrate/commit/f2213cbddc6b7086bac3a361b80a18bfb9769f44))

## [0.81.0](https://github.com/geoah/substrate/compare/v0.80.0...v0.81.0) (2026-09-15)

### ⚠ BREAKING CHANGES

* **engine:** a dangling mustExist reference is a 422 validation problem naming the property ([#566](https://github.com/geoah/substrate/issues/566)) ([204d0fe](https://github.com/geoah/substrate/commit/204d0fe09707486c983874a88991a344e9d31288))

* **Breaking:** A write naming an absent `mustExist` referent answers `422 validation`, not `404`
  1. Handle a dangling referent under `422`: read `problemDetails[].path` to
     find the property, then fix the value or create the referent first.
  2. Keep `404` for "the record at this path does not exist".

### Fixed

* **engine:** a dangling mustExist reference is a 422 validation problem naming the property ([#566](https://github.com/geoah/substrate/issues/566)) ([204d0fe](https://github.com/geoah/substrate/commit/204d0fe09707486c983874a88991a344e9d31288))

## [0.80.0](https://github.com/geoah/substrate/compare/v0.79.1...v0.80.0) (2026-09-15)

### ⚠ BREAKING CHANGES

* **engine:** a failed accept of a patch request answers 409 conflict with the reason, never "version conflict" ([#564](https://github.com/geoah/substrate/issues/564)) ([5bf4861](https://github.com/geoah/substrate/commit/5bf4861389d297d9a47d0096cd31a8c9ffc18509))

* **Breaking:** A failed accept of a `recordpatchrequest` answers `409 conflict` naming its reason
  1. Treat `409 conflict` on an accept as "the change no longer applies":
     read the reason from `message` or from the request's conflict
     annotation, then reject or re-propose. Do not retry the same accept.
  2. Keep treating a `409` whose message says "version conflict" as a stale
     `ifVersion`: re-read the request and retry.

### Added

* **engine:** the judge is told its reply contract, reads a fenced verdict, and may expand the diff's referents ([#561](https://github.com/geoah/substrate/issues/561)) ([e3695cd](https://github.com/geoah/substrate/commit/e3695cd2ac194eff976e35b268c60fab169896e4))
* **vocabulary:** triggerrun carries the callable as a reference, and callable's description says what it stores ([#565](https://github.com/geoah/substrate/issues/565)) ([5fb5d10](https://github.com/geoah/substrate/commit/5fb5d10b297d9fed81b7a430696ebfc97a87c114))

### Fixed

* **engine:** a failed accept of a patch request answers 409 conflict with the reason, never "version conflict" ([#564](https://github.com/geoah/substrate/issues/564)) ([5bf4861](https://github.com/geoah/substrate/commit/5bf4861389d297d9a47d0096cd31a8c9ffc18509))
* **runner:** function bodies trust the system certificate bundle when the interpreter ships none ([#562](https://github.com/geoah/substrate/issues/562)) ([ddb6c2e](https://github.com/geoah/substrate/commit/ddb6c2e7ce77402719bf3c057d7abe8642914d5f))
* **engine:** a state property added to a kind with live records backfills its initial state at admission ([#563](https://github.com/geoah/substrate/issues/563)) ([2e4f48d](https://github.com/geoah/substrate/commit/2e4f48da21258a4ae6a59a8eeb24cd422b11286e))

## [0.79.1](https://github.com/geoah/substrate/compare/v0.79.0...v0.79.1) (2026-09-15)

### Fixed

* **cli:** apply renders every problem a 422 carries, details first ([#558](https://github.com/geoah/substrate/issues/558)) ([6c0238f](https://github.com/geoah/substrate/commit/6c0238fb6af40c6bcd7aa4d22c90224b83202d42))
* **runner:** the SDK's list accepts the REST string forms of orderBy ([#559](https://github.com/geoah/substrate/issues/559)) ([f24d12c](https://github.com/geoah/substrate/commit/f24d12c2ccf50592242e5459c6fdb96a9d92d0ca))
* **engine:** a refused label or annotation key names the rule it broke, and the docs say who may write which namespace ([#560](https://github.com/geoah/substrate/issues/560)) ([5877867](https://github.com/geoah/substrate/commit/5877867bb23d84843fb75cc8cb3c988efe28d8b6))

## [0.79.0](https://github.com/geoah/substrate/compare/v0.78.0...v0.79.0) (2026-09-14)

### ⚠ BREAKING CHANGES

* recurrence is core, the window read computes occurrences, and the Google mirror copies masters and exceptions ([#544](https://github.com/geoah/substrate/issues/544)) ([e31a5ac](https://github.com/geoah/substrate/commit/e31a5ac8a25d0a0fe7a5d4513601828fa6bc1452))

* **Breaking:** Mirror Google Calendar recurring events as one series row plus exceptions
  1. Read calendar ranges with both bounds on `at` and both kinds in
     `filter.kinds`, as above.
  2. Follow an exception to its series through its `recurrenceOf` reference.
  3. Nothing for stored data: the first sync after the upgrade converts it.

* **Breaking:** Remove `GET /api/v1/occurrences`; a two-sided `at` filter computes occurrences
  1. Replace calls to `/api/v1/occurrences` with the window read above, and
     page it with `first` and `after` instead of `limit`.
  2. Treat a row with `computed: true` as read-only unless its kind binds
     `override`; then a `PUT` at its id materializes that one occurrence.
  3. In your own kind declarations, bind `substrate.reamde.dev/core/recurring`
     instead of the scheduling sample's `recurring`. A bare trait name is
     refused in declarations from v0.91.0 (decision record 0098).

### Added

* recurrence is core, the window read computes occurrences, and the Google mirror copies masters and exceptions ([#544](https://github.com/geoah/substrate/issues/544)) ([e31a5ac](https://github.com/geoah/substrate/commit/e31a5ac8a25d0a0fe7a5d4513601828fa6bc1452))

### Fixed

* **engine:** a write appends the rows another process committed instead of latching until restart ([#542](https://github.com/geoah/substrate/issues/542)) ([cbaae3f](https://github.com/geoah/substrate/commit/cbaae3f0e3d0e768bd6c7381b44e257fab550875))
* **engine:** a snippet cuts on a rune boundary, and text no row stores is refused as validation ([#543](https://github.com/geoah/substrate/issues/543)) ([ea0dde1](https://github.com/geoah/substrate/commit/ea0dde138a560355d62694a2a0ae946800fd0fb3))

## [0.78.0](https://github.com/geoah/substrate/compare/v0.77.1...v0.78.0) (2026-09-14)

### Added

* **vocabulary:** a kind grant may glob, and a glob never reaches auth material ([#541](https://github.com/geoah/substrate/issues/541)) ([c4a381a](https://github.com/geoah/substrate/commit/c4a381ace3cebe082e40dbca09e86229ec7aa9d8))

## [0.77.1](https://github.com/geoah/substrate/compare/v0.77.0...v0.77.1) (2026-09-14)

### Fixed

* **console:** a reference in a table cell is the referent's pill, not {ref} ([#538](https://github.com/geoah/substrate/issues/538)) ([db139fa](https://github.com/geoah/substrate/commit/db139fa3812bd4576a37e94ddb122d977ef02fd4))

## [0.77.0](https://github.com/geoah/substrate/compare/v0.76.0...v0.77.0) (2026-09-14)

### Added

* **console:** read a declared object as its fields, not as a JSON blob ([#537](https://github.com/geoah/substrate/issues/537)) ([f3bfc88](https://github.com/geoah/substrate/commit/f3bfc8871b82040618f40b77c1cbdcf8cc4c44d0))

## [0.76.0](https://github.com/geoah/substrate/compare/v0.75.0...v0.76.0) (2026-09-12)

### ⚠ BREAKING CHANGES

* the registry shows what a bundle adds, the llm kinds get their own package, and provider installs work in compose ([830f460](https://github.com/geoah/substrate/commit/830f460e4be52450f2ea281f936035047bc9d2c4))
* remove GraphQL and fold every record read into GET /api/v1/records ([#531](https://github.com/geoah/substrate/issues/531)) ([0c152b7](https://github.com/geoah/substrate/commit/0c152b7c54fb1ca1940046c9ea6786c8e3ef5480))

* **Breaking:** Remove `POST /api/v1/graphql` and read every list at `GET /api/v1/records`
  1. Rewrite each call with the table. Put every kind in `filter.kinds`; a
     GraphQL inline fragment is not needed, because each record carries all
     its `properties`.
  2. Replace a GraphQL join with `expand=<reference property>` on the list and
     read referents from `included`, keyed by record path.
  3. Discard list cursors saved before the upgrade. A cursor binds its filter,
     and one from a replaced history answers `410 compacted`.
  4. In each agent's `tools:`, replace `substrate.reamde.dev/core/graphql` with
     `substrate.reamde.dev/core/query`, and `substrate.reamde.dev/core/mutate`
     with `substrate.reamde.dev/core/write` (`{op, kind, id, input,
     ifVersion}`). An agent naming a removed tool is quarantined until it does.
  5. Upgrade `substratectl` to 0.76.0 or later. Ranked search is
     `substratectl search <query>`; `get` takes `--expand` and `--referencing`.

* **Breaking:** Move the four `core/llm*` kinds to the seeded `substrate.reamde.dev/llm` package
  1. Nothing for stored data: the boot upgrade moves the rows and references.
  2. Replace the four old references in client code, saved filters and
     `apply -f` documents, including `provider:` references in agent
     manifests kept outside the server.
  3. Re-bookmark console pages for the old kinds.

* **Breaking:** Write trigger delivery rows as `substrate.reamde.dev/core/triggerrun`
  1. Replace `substrate.reamde.dev/core/run` with
     `substrate.reamde.dev/core/triggerrun` wherever a client lists or watches
     delivery attempts.
  2. To read attempts from before the upgrade, list the old kind as well; the
     engine no longer writes or prunes it.

* **Breaking:** Unset `SUBSTRATE_INVITE_CODE` opens registration instead of closing it
  1. On any server reachable by someone other than you, set
     `SUBSTRATE_INVITE_CODE` to a long random value nobody is given, then
     restart. An empty value is the same as unset.
  2. On a compose deployment that is not a laptop, also set
     `SUBSTRATE_INSECURE_DISABLE_TOTP=false` so the second factor is verified
     again. A user who enrolled an authenticator before the upgrade keeps
     using it: the server still holds the sealed seed.
  3. In a client, read `registration.inviteRequired` instead of
     `registration.open`, and stop treating `501 unsupported` from the
     register door as "closed".

* **Breaking:** Rename the `web` sample to `samples.substrate.reamde.dev/readinglist`
  1. If you never imported `web`, nothing.
  2. If you did and want the maintained version, import `readinglist` and
     write the deny list into its `denyDomains` setting. The two packages have
     different kind references, so records of `<authority>/web/page` are not
     carried to `<authority>/readinglist/page`.

### Added

* the registry shows what a bundle adds, the llm kinds get their own package, and provider installs work in compose ([830f460](https://github.com/geoah/substrate/commit/830f460e4be52450f2ea281f936035047bc9d2c4))
* remove GraphQL and fold every record read into GET /api/v1/records ([#531](https://github.com/geoah/substrate/issues/531)) ([0c152b7](https://github.com/geoah/substrate/commit/0c152b7c54fb1ca1940046c9ea6786c8e3ef5480))

## [0.75.0](https://github.com/geoah/substrate/compare/v0.74.0...v0.75.0) (2026-09-10)

### ⚠ BREAKING CHANGES

* **runner:** remove the go function runtime ([121b4e9](https://github.com/geoah/substrate/commit/121b4e942f59575e405033ae09459c813dad1b1a))
* **samples:** remove the seven sample packages nothing imports ([f47c21f](https://github.com/geoah/substrate/commit/f47c21f5930406398536548ac30c85df2544549f))

* **Breaking:** The `go` function runtime is removed and `runtime: go` is refused
  1. Rewrite each Go body in Python. The entrypoint is `main(input, host)`;
     [functions](docs/functions.md) documents the `host` object.
  2. Set `runtime: python` on the declaration and apply it.
  3. Rewrite every `.go` entry under a bundle's `modules` as a `.py` module.
  4. Do steps 1 to 3 before the upgrade. If no declaration used `runtime: go`,
     there is nothing to do.

* **Breaking:** The catalog stops shipping seven sample packages
  1. For a repository that already holds a copy, nothing.
  2. To declare one of these packages on a new repository, take its files from
     `samples/<name>/` at tag `v0.74.0` and declare them by hand. No catalog
     door serves them.

## [0.74.0](https://github.com/geoah/substrate/compare/v0.73.0...v0.74.0) (2026-09-10)

### ⚠ BREAKING CHANGES

* **substrate:** fold the optional seams into Dataset and Service ([f3c7a13](https://github.com/geoah/substrate/commit/f3c7a130dee9462c179dda58ac4b88fe16cc3552))

## [0.73.0](https://github.com/geoah/substrate/compare/v0.72.0...v0.73.0) (2026-09-10)

### ⚠ BREAKING CHANGES

* **blobs:** remove the S3 backend and ship fs alone ([4fcea33](https://github.com/geoah/substrate/commit/4fcea33a80480113d748ac73bad7d8d509f3fcf5))

* **Breaking:** The `s3` blob backend and every `SUBSTRATE_BLOB_*` variable are removed
  1. With `SUBSTRATE_BLOB_STORE` unset or `fs`, remove the variable. Nothing
     else changes.
  2. With `s3`, stop the server first. Copy each object
     `<prefix><authority>/<digest>` from the bucket to
     `$SUBSTRATE_DATA_ROOT/repositories/<authority>/blobs/<digest>`. Remove
     every `SUBSTRATE_BLOB_*` variable. Start v0.73.0 and run
     `substratectl repository verify <repository>` for each repository.
  3. After the upgrade, take a new `substratectl export` or
     `substratectl repository snapshot` to replace any copy written before it.

## [0.72.0](https://github.com/geoah/substrate/compare/v0.71.0...v0.72.0) (2026-09-10)

### ⚠ BREAKING CHANGES

* **cli,api:** remove edit, user password, user totp, reembed route ([2a4112a](https://github.com/geoah/substrate/commit/2a4112ac5f0e905bb341390d4bbef3596e60f133))
* **cli,api:** remove edit, user password, user totp, reembed route ([dc52087](https://github.com/geoah/substrate/commit/dc52087ab83b248cd6297585dcc4f34e6afb8e46))

* **Breaking:** `substratectl edit`, `user password`, `user totp` and `POST /api/v1/embeddings/reembed` are removed
  1. Replace `substratectl edit <kind> <id>` with a get, an edit and an apply:

     ```
     substratectl get ada.example.com/tasks/task t1 -o yaml > t1.yaml
     $EDITOR t1.yaml
     substratectl apply -f t1.yaml
     ```

  2. Change a password or a second factor on the console's account page.
  3. Replace a call to `POST /api/v1/embeddings/reembed` with the operator
     command on the server's host. It runs beside a live server:

     ```
     substratectl --dsn "$DATABASE_URL" repository reembed <repository>
     ```

     `--all` takes the place of the route's `{"all": true}` body.

## [0.71.0](https://github.com/geoah/substrate/compare/v0.70.0...v0.71.0) (2026-09-09)

### ⚠ BREAKING CHANGES

* remove recovery enroll and the deprecated upgrade renames ([244df02](https://github.com/geoah/substrate/commit/244df022c8a755109274ca82857ed44d32162ac9))

* **Breaking:** `POST /recovery/enroll` is removed and `upgrade.renames` leaves the wire
  1. Read renames from `upgrade.steps`, keeping the entries whose `step` is
     `rename`. `kind`, `from`, `to` and `records` hold the values `renames`
     held.
  2. Remove any call to `POST /recovery/enroll` or
     `substratectl recovery enroll`. There is no replacement.

## [0.70.0](https://github.com/geoah/substrate/compare/v0.69.0...v0.70.0) (2026-09-09)

### ⚠ BREAKING CHANGES

* **engine:** squash the migrations into one initial schema ([0b98b51](https://github.com/geoah/substrate/commit/0b98b516af369f54bf8959fc60928dda6528eeff))

* **Breaking:** The server refuses every database migrated before v0.70.0
  1. Stop the v0.69.0 server. Back up `$SUBSTRATE_DATA_ROOT` and
     `SUBSTRATE_CREDENTIAL_KEY`.
  2. Create an empty database and point `DATABASE_URL` at it.
  3. Start v0.70.0 with the same `SUBSTRATE_DATA_ROOT` and
     `SUBSTRATE_CREDENTIAL_KEY`. The boot creates each repository's row from
     its directory and replays its changelog.
  4. For each repository, run
     `SUBSTRATE_CREDENTIAL_KEY=… DATABASE_URL=… SUBSTRATE_DATA_ROOT=… substratectl repository verify <repository>`.
  5. Expect clients to re-list once: the import mints a new history
     generation, so saved change cursors no longer resume.
  6. On v0.68.0 or earlier, no path exists: register again on v0.70.0 and
     write the data back.

## Before v0.70.0

A database migrated before v0.70.0 cannot be upgraded in place (the v0.70.0
entry above moves the data root onto an empty database instead), so the
releases from v0.1.0 to v0.69.0 are not listed here. Each is on the
[releases page](https://github.com/geoah/substrate/releases) with its commits.
