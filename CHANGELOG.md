# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.21.144](https://github.com/flanksource/clicky/compare/v1.21.143...v1.21.144) (2026-12-31)


### ✨ Features

* **cache:** add source middleware, shared loads and shared rate limits ([f1413e7](https://github.com/flanksource/clicky/commit/f1413e762ffaf64bdebd6540832d673e97623bf4))


### 🐛 Bug Fixes

* **cache:** batch checked markers and preserve overlapping limit windows ([e22bd9c](https://github.com/flanksource/clicky/commit/e22bd9cd3f97e90218b16e58f18d12b8235c5c64))
* **cache:** bound shared loads by lease and fix limit bucket expiry and merging ([cf7f190](https://github.com/flanksource/clicky/commit/cf7f190965f4e4532b3837d5c6210b30b41ebb2a))
* **cache:** keep responses with malformed limit headers and bound detached writes ([c9bb2bd](https://github.com/flanksource/clicky/commit/c9bb2bd9a297ad225e8daff607bc44e915cb6449))
* **cache:** read rate limit headers at the width they are stored ([73a5d89](https://github.com/flanksource/clicky/commit/73a5d89f2f727f0258e3c78f052eb7d582152b63))

## [1.21.143](https://github.com/flanksource/clicky/compare/v1.21.142...v1.21.143) (2026-12-31)


### ✅ Tests

* **exec:** Handle Windows SYSTEMROOT env var in observe tests ([e08a8b6](https://github.com/flanksource/clicky/commit/e08a8b6bcf0f22e87dc90bc1d699e1738db59c0a))


### ✨ Features

* **exec:** report process group and capture start-time env keys ([9b259e0](https://github.com/flanksource/clicky/commit/9b259e05d4586e5087da83bb56c858f92e4d2519))
* **exec:** share process observers with os/exec callers ([6512af2](https://github.com/flanksource/clicky/commit/6512af2422c7d2d533c2c6927cff9a21a2c5f283))


### 🐛 Bug Fixes

* **api:** fix MDX span attribute quoting for Tailwind theme apostrophes ([e74b856](https://github.com/flanksource/clicky/commit/e74b8564111c8da663de8c4adaf7cdad3971af9d))
* **cache:** drop partitioned records when a collection's indexes reload ([8c825f4](https://github.com/flanksource/clicky/commit/8c825f40f0ecfe0595c88f60c18fab8d92645598))
* **cache:** fix duplicate catalog change events and mirror flags before arg validation ([59fa998](https://github.com/flanksource/clicky/commit/59fa998bf4933c3fad7b71eaddc594dab980f3fd))
* **cache:** retry a collection's first changelog read instead of failing to open ([cc9aad5](https://github.com/flanksource/clicky/commit/cc9aad5930e970be06fea3a476da50a5d3cbb2d4))
* **entity:** Print the partial result of an action that fails ([970860a](https://github.com/flanksource/clicky/commit/970860ac5a4c6ba4d0ea17867946b61a1b0f9ecc))
* **markdown:** escape colour attributes in rendered spans ([7446517](https://github.com/flanksource/clicky/commit/74465170e055d4c38f7f5d6d4a3b0b344118b34b))
* **mcp:** deliver typed action flags and keep stdio shutdown quiet ([fa95447](https://github.com/flanksource/clicky/commit/fa95447d0e0789cdaad19572c5c0ee901543b125))
* **mcp:** keep task diagnostics off MCP stdio protocol stdout ([bfb5225](https://github.com/flanksource/clicky/commit/bfb5225d6fa3ca7b004b9fdc7030428c983d1d2b))
* **process:** list the host's processes when one of them shows no command ([2841f76](https://github.com/flanksource/clicky/commit/2841f766bb22f2424328b6452e4e82486a03a78f))


### 👷 CI/CD

* pin the actions of the release and docs workflows to commits, which the repository requires ([11a21be](https://github.com/flanksource/clicky/commit/11a21be971db739ea0a35ae9bc8db1afe780da11))
* pin the actions of the test workflow to commits ([ba7602c](https://github.com/flanksource/clicky/commit/ba7602c5548d8291bc9de21dfb774d19e5c09181))
* send gavel results to the hosted gavel ([64b6c8c](https://github.com/flanksource/clicky/commit/64b6c8c54b6a3bb9afe52876cc5747f28543862a))

## [1.21.142](https://github.com/flanksource/clicky/compare/v1.21.141...v1.21.142) (2026-12-27)


### 🐛 Bug Fixes

* **process:** list processes even if one exits while its CPU time is read ([#309](https://github.com/flanksource/clicky/issues/309)) ([7425fa1](https://github.com/flanksource/clicky/commit/7425fa13d88ed7195ff33018dcf73d22d7d80133))

## [1.21.141](https://github.com/flanksource/clicky/compare/v1.21.140...v1.21.141) (2026-12-25)


### 📦 Build System

* type-check with tsrs instead of tsc ([6bb92cb](https://github.com/flanksource/clicky/commit/6bb92cb3af20508a39a0710dffd73bdcf84c288d))

## [1.21.140](https://github.com/flanksource/clicky/compare/v1.21.139...v1.21.140) (2026-12-24)


### ✨ Features

* **api:** draw a label badge as an SVG image ([cd7ccf8](https://github.com/flanksource/clicky/commit/cd7ccf8eb225325e02d9119274000ed740f0264c))

## [1.21.139](https://github.com/flanksource/clicky/compare/v1.21.138...v1.21.139) (2026-12-24)


### ✨ Features

* **jsonrpc:** add a JSON-RPC client, server and process host over stdio ([64f20c6](https://github.com/flanksource/clicky/commit/64f20c609500e0c4ed073de57df502d7e551e3ae))

## [1.21.138](https://github.com/flanksource/clicky/compare/v1.21.137...v1.21.138) (2026-12-23)


### 🔧 Maintenance

* **deps:** bump postcss-selector-parser ([edb66bd](https://github.com/flanksource/clicky/commit/edb66bd6f5cc35dea4da4ceb5def1d7420fe7816))

## [1.21.137](https://github.com/flanksource/clicky/compare/v1.21.136...v1.21.137) (2026-12-23)


### ✨ Features

* **task:** Track task activity and declared expected waits for stall detection ([9cbc6e8](https://github.com/flanksource/clicky/commit/9cbc6e81ee50c3dd18493e2b1252c4acb4d10a7f))


### 🐛 Bug Fixes

* **task:** fix stall watchdog activity tracking for task logging and status ([89b253e](https://github.com/flanksource/clicky/commit/89b253ee75f5ada919c21a1d1fe192e48d74f611))

## [1.21.136](https://github.com/flanksource/clicky/compare/v1.21.135...v1.21.136) (2026-12-23)


### ✨ Features

* **cache/collection:** let other indexes use the spelling rules of a text search ([a7bc123](https://github.com/flanksource/clicky/commit/a7bc123c3d866d88d7c004d16e262898eba2a9a3))

## [1.21.135](https://github.com/flanksource/clicky/compare/v1.21.134...v1.21.135) (2026-12-23)


### ⚡ Performance Improvements

* **exec:** sample supervised processes from one process table read ([2d92d4e](https://github.com/flanksource/clicky/commit/2d92d4e96ad8ab659048116c9ab5be6ad0d0991a))
* **process:** read open files and sockets without lsof ([10af692](https://github.com/flanksource/clicky/commit/10af692de98dfffc785682888bb0fc5a232dfaa1))


### 🐛 Bug Fixes

* **exec:** keep watching ports after a failed read ([92c50d0](https://github.com/flanksource/clicky/commit/92c50d05a3319fa9039ef3120f2b5774567034c7))

## [1.21.134](https://github.com/flanksource/clicky/compare/v1.21.133...v1.21.134) (2026-12-23)


### ✨ Features

* **cache/collection:** search records by text and hold whole catalogs ([442c3d1](https://github.com/flanksource/clicky/commit/442c3d1fa91af47f06df9098ee62fea90e71d74e))

## [1.21.133](https://github.com/flanksource/clicky/compare/v1.21.132...v1.21.133) (2026-12-23)


### 📚 Documentation

* **skills:** add a guide to CEL Scripts for tools ([0cead10](https://github.com/flanksource/clicky/commit/0cead10a50c61d014f186897f10bcc9081f430f5))

## [1.21.132](https://github.com/flanksource/clicky/compare/v1.21.131...v1.21.132) (2026-12-23)


### ♻️ Code Refactoring

* **task:** extract pty dimension clamping into helper and test edge cases ([68337c5](https://github.com/flanksource/clicky/commit/68337c5759e3df9c87f29913599782116ef9100d))


### ✅ Tests

* **exec:** allow for Linux's process start time precision ([93c0782](https://github.com/flanksource/clicky/commit/93c0782dea4a3f445cd99abf5d31bc5dd7dda562))


### ✨ Features

* **celscript:** let tool calls run a CEL Script over the full result ([9ac7c2d](https://github.com/flanksource/clicky/commit/9ac7c2d57dbc829a79b731a0630d029716a85ed8))


### 🐛 Bug Fixes

* **cache/collection:** keep a rival's record when CreateMissing races its creation ([b9b4445](https://github.com/flanksource/clicky/commit/b9b44456d2b37953a90e0c9c100e495d44c0cf66))
* **celscript:** reject a first page that ignored the requested offset ([1fa7ae4](https://github.com/flanksource/clicky/commit/1fa7ae4d96c20ed3a5bf41ca84a34aed33ababf8))
* **release:** let make tidy recreate a missing nested go.sum ([d7758e6](https://github.com/flanksource/clicky/commit/d7758e6c9927f1106d36c87086da920607fb5796))
* **release:** tidy cache/swr and check nested modules on pull requests ([7ab1c86](https://github.com/flanksource/clicky/commit/7ab1c866aa3ea0f0998a233b9f9c5afd9a03906b))
* **task:** fix live output terminal detection and clamp terminal size ([00e8701](https://github.com/flanksource/clicky/commit/00e8701bf6f09e1e141dd244c5cc75b20d514ac4))
* **task:** stop live task display flicker and stdout corruption ([d93b933](https://github.com/flanksource/clicky/commit/d93b933a61382f44803955487cd17da29cf38842))


### 📦 Build System

* include the telltale module in make tidy ([65eb450](https://github.com/flanksource/clicky/commit/65eb45043fef29c323f256f2d9ad8cf8f6f1f85a))
* **cache/swr:** move the workspace to go 1.27.5 ([7364e81](https://github.com/flanksource/clicky/commit/7364e816e2dd2ac3c6bdab3cf57682920bfba07e))


### 🔧 Maintenance

* **deps:** bump gomplate to v4.0.15 and keep Kubernetes filter functions ([1b8f8cc](https://github.com/flanksource/clicky/commit/1b8f8cc2c3990a2f98caf2487610c1e1e153133e))

## [1.21.131](https://github.com/flanksource/clicky/compare/v1.21.130...v1.21.131) (2026-12-21)


### ✨ Features

* **formatters:** package standalone HTML reports and compose saved exports ([197fe71](https://github.com/flanksource/clicky/commit/197fe713f01b7a2d0273a517b7bc80632be4f820))

## [1.21.130](https://github.com/flanksource/clicky/compare/v1.21.129...v1.21.130) (2026-12-20)


### ✨ Features

* **cache:** add batch reads and create-missing option to collection updates ([23d2bed](https://github.com/flanksource/clicky/commit/23d2bedb0827ff2c64e08bb4cda6fa74a1f19e1a))

## [1.21.129](https://github.com/flanksource/clicky/compare/v1.21.128...v1.21.129) (2026-12-19)


### 🔧 Maintenance

* **example:** refresh the generated entity webapp entry point ([4a0bc21](https://github.com/flanksource/clicky/commit/4a0bc2166d2c6157139e7291217336758f47b244))

## [1.21.128](https://github.com/flanksource/clicky/compare/v1.21.127...v1.21.128) (2026-12-18)


### ✨ Features

* **email:** render structured notifications with branded cards and actions ([854efde](https://github.com/flanksource/clicky/commit/854efde6f795c4df6541c645ff10f533ebb8a320))

## [1.21.127](https://github.com/flanksource/clicky/compare/v1.21.126...v1.21.127) (2026-12-17)


### 🔧 Maintenance

* **deps:** bump the npm_and_yarn group across 2 directories with 2 updates ([4d12f23](https://github.com/flanksource/clicky/commit/4d12f231690111182a5404826cb887d41fbf44a7))

## [1.21.126](https://github.com/flanksource/clicky/compare/v1.21.125...v1.21.126) (2026-12-17)


### ✨ Features

* **api:** add platform-aware markdown rendering for alerts, badges, status and changes ([2e8c0be](https://github.com/flanksource/clicky/commit/2e8c0be06c75988098eba0225826e5e6736b8b1c))
* **formatters:** Add gfm and gfm-azure-devops Markdown formats for PR comments ([b27ee30](https://github.com/flanksource/clicky/commit/b27ee3027a52e6bfc46d5ca0cf20dbbc11451383))


### 🐛 Bug Fixes

* **formatters:** let registered custom formatters override markdown platform formats ([976b22a](https://github.com/flanksource/clicky/commit/976b22ab51c007741ccf971d9462ab2c91469714))
* **formatters:** stop labeling registered gfm formatters as markdown ([0d693fa](https://github.com/flanksource/clicky/commit/0d693fa78ba41f70e8312092130bedb7db1fb50f))

## [1.21.125](https://github.com/flanksource/clicky/compare/v1.21.124...v1.21.125) (2026-12-16)


### ✅ Tests

* **help:** verify shortcut alignment with the Markdown platform flag ([74e469f](https://github.com/flanksource/clicky/commit/74e469f11d39425433dc03a470b95e9d575469a7))


### ✨ Features

* **markdown:** honor GitHub and Azure DevOps formatting capabilities ([2579eb1](https://github.com/flanksource/clicky/commit/2579eb1cbcc184de125f19c981df0b480259b557))


### 🐛 Bug Fixes

* **markdown:** preserve platform defaults and omit empty badges ([37efd0b](https://github.com/flanksource/clicky/commit/37efd0b8e64e3ef974a5fe87a923d2a0b2274ab8))

## [1.21.124](https://github.com/flanksource/clicky/compare/v1.21.123...v1.21.124) (2026-12-16)


### ✨ Features

* **cache:** share byte-bounded local SWR snapshots across typed loaders ([f9f5838](https://github.com/flanksource/clicky/commit/f9f5838f0bf994ce8ffa491b09377a6f490acadc))


### 🐛 Bug Fixes

* **cache:** fix stale group accounting and unreported panics in local swr pool ([4ef64ef](https://github.com/flanksource/clicky/commit/4ef64ef7f69a8b27e38b4a275c03466b63e713a4))
* **cache/swr:** enforce MaxLocalAge and release cold keys when loader panics ([01586ab](https://github.com/flanksource/clicky/commit/01586ab852bde5c460d71cfb9a90bcdaa9d452f8))

## [1.21.123](https://github.com/flanksource/clicky/compare/v1.21.122...v1.21.123) (2026-12-14)


### 🐛 Bug Fixes

* **release:** stop publishing to the nonexistent Homebrew tap and Scoop bucket ([c98d997](https://github.com/flanksource/clicky/commit/c98d9976ffaae77e115b7723e8fa7485610d2437))

## [1.21.122](https://github.com/flanksource/clicky/compare/v1.21.121...v1.21.122) (2026-12-14)


### ✅ Tests

* **process:** move the ps subtree spec to a unix-only file so the package vets on Windows ([0c26337](https://github.com/flanksource/clicky/commit/0c263374c27e97e486b120636ea288d2713a9ce4))


### 🐛 Bug Fixes

* **cache/collection:** stop processes writing a dropped scope's snapshot back during DropScope ([743184a](https://github.com/flanksource/clicky/commit/743184a98d65c264a252d460225197300a679062))

## [1.21.121](https://github.com/flanksource/clicky/compare/v1.21.120...v1.21.121) (2026-12-14)


### 🐛 Bug Fixes

* **release:** publish GitHub releases from a draft so GoReleaser can attach assets under immutable releases ([081cc67](https://github.com/flanksource/clicky/commit/081cc67a97a83e247fdf803dfe16426619ba8945))

## [1.21.120](https://github.com/flanksource/clicky/compare/v1.21.119...v1.21.120) (2026-12-14)


### 🐛 Bug Fixes

* **release:** stop uploading examples as loose release assets ([6572e3f](https://github.com/flanksource/clicky/commit/6572e3f7f6bc89677de3897e3131fa7b5da5f4f1))

## [1.21.119](https://github.com/flanksource/clicky/compare/v1.21.118...v1.21.119) (2026-12-14)


### 🐛 Bug Fixes

* **process:** bound-check the pid before narrowing it to int32 ([34659bb](https://github.com/flanksource/clicky/commit/34659bb0ee0be022ed80510aab54d7ee32f81a85))
* **process:** read linux CPU time from /proc at clock-tick resolution ([486c582](https://github.com/flanksource/clicky/commit/486c582e27411a25f015dcae3957f4b3d9f5a5e5))

## [1.21.118](https://github.com/flanksource/clicky/compare/v1.21.117...v1.21.118) (2026-12-14)


### 🐛 Bug Fixes

* **examples:** bump entity webapp clicky-ui to 0.3.101 for EntityConsole ([3c85096](https://github.com/flanksource/clicky/commit/3c850964924724e5f0827acfadcc3ed79e8eed11))
* **release:** make GoReleaser templates, build target, tags and docker context valid ([f7cf800](https://github.com/flanksource/clicky/commit/f7cf800787608981fb5bcbc7264ac6b76badb6be))

## [1.21.117](https://github.com/flanksource/clicky/compare/v1.21.116...v1.21.117) (2026-12-14)


### ⚠ BREAKING CHANGES

* renderCommandError no longer takes a name argument and no longer logs failures. SSE HubOptions.Identity, when set, denies connections with an empty identity.

### ✨ Features

* add scoped listeners, SSE identity binding, and live viewport rendering ([3b2a9a5](https://github.com/flanksource/clicky/commit/3b2a9a57eafe8e0b335d4eb02f272bcb48102ef3))
* **cache:** Add filesystem blob cache with coalesced fills and provider writeback ([e997509](https://github.com/flanksource/clicky/commit/e9975092d096090ec3ee024e6e15504bbcd21052))
* **cache:** add ordered materializer with bounded replay and change feeds ([7f3e2df](https://github.com/flanksource/clicky/commit/7f3e2df6e9093252b38fdcbbd53b9da9a2d34ffe))
* **cache:** Add partitioned change feeds with per-stream cursors and resets ([918c8c6](https://github.com/flanksource/clicky/commit/918c8c64057c853abbe2ffa2e6f5f0fa3d712102))
* **cache:** add partitioned collections with scoped access, moves and prewarm-all ([48fc421](https://github.com/flanksource/clicky/commit/48fc4214f6b74a4ef0ee52ac6de64d06531e830c))
* **devtools:** add debug console for entity operations and cache inspection ([ba4a8cc](https://github.com/flanksource/clicky/commit/ba4a8cc3feffbfd5be26aabbb0e6cb26f787b42f))
* **fe:** add devtools console and team collection cache to entity demo ([000bf37](https://github.com/flanksource/clicky/commit/000bf37f7de5622d2d6ac876d85ba9c126ad287b))
* **valkey:** publish guarded change batches atomically across multiple logs ([286138d](https://github.com/flanksource/clicky/commit/286138d1f593d3b9efb531b3dd13712e912740f3))


### 🐛 Bug Fixes

* **cache:** protect refreshes from stale writes ([e7020d2](https://github.com/flanksource/clicky/commit/e7020d2407dff4f25590edcdfe53b4f1e5186a15))
* **cache/swr:** drop stale root clicky go.sum entry that fails release pinning ([68889ba](https://github.com/flanksource/clicky/commit/68889ba26e864b73d1ee146603ccc62697123173))


### 📚 Documentation

* **devtools:** document debug console access and fix middleware example ([38cc129](https://github.com/flanksource/clicky/commit/38cc12906de04c030d8dda8bbcae1a3afe698d2c))

## [1.21.116](https://github.com/flanksource/clicky/compare/v1.21.115...v1.21.116) (2026-12-13)


### 🐛 Bug Fixes

* **ci:** build before OpenAPI tests ([cfbddd4](https://github.com/flanksource/clicky/commit/cfbddd4dae7c66d171074d5071d802f48c962a7f))
* **entity:** report command errors once ([f885947](https://github.com/flanksource/clicky/commit/f885947113712c7123f435828787a954d77a023b))

## [1.21.115](https://github.com/flanksource/clicky/compare/v1.21.114...v1.21.115) (2026-12-13)


### ✨ Features

* **devtools:** capture request timings and inspect cache activity ([c5f9fda](https://github.com/flanksource/clicky/commit/c5f9fda5faf3fc2088a39011f55a26b5d9740462))


### 🐛 Bug Fixes

* **cache:** fix torn hit snapshots and console paging, HEAD, stream release, and hijack unwrap ([b29c198](https://github.com/flanksource/clicky/commit/b29c1987197ef2711940a011e89fe27d8f131982))
* **devtools:** wait for in-flight write deadline callback before stream handler returns ([7525a0b](https://github.com/flanksource/clicky/commit/7525a0bd44ddb552f582df0615c921c7d7afe575))


### 💄 Style

* **devtools:** fix indentation of reflect.Slice case in console observer ([31049a3](https://github.com/flanksource/clicky/commit/31049a3682ad2225d50b4e71e78265d4266ad3bf))

## [1.21.114](https://github.com/flanksource/clicky/compare/v1.21.113...v1.21.114) (2026-12-13)


### 📚 Documentation

* document collection cache tiers and add layers diagram ([c2d1482](https://github.com/flanksource/clicky/commit/c2d148234cf7be2bb647fc9a3a5f9d551bdf9e2e))

## [1.21.113](https://github.com/flanksource/clicky/compare/v1.21.112...v1.21.113) (2026-12-12)


### ✨ Features

* **entity:** add plain sub commands ([#271](https://github.com/flanksource/clicky/issues/271)) ([3b1bd46](https://github.com/flanksource/clicky/commit/3b1bd4684eacd9da693c7bafc68c021e18dee466))

## [1.21.112](https://github.com/flanksource/clicky/compare/v1.21.111...v1.21.112) (2026-12-11)


### ✅ Tests

* **cache:** make caughtUp generic and sync follower before prewarm test ([327af9d](https://github.com/flanksource/clicky/commit/327af9d55bd58bb2d57c81bbd8a51b415113dc83))


### ✨ Features

* **rpc:** Carry per-call working directory on context instead of shared flag ([063bbc8](https://github.com/flanksource/clicky/commit/063bbc8014a1d4234715045dc724479e02760a2f))
* **rpc:** serve only the operations an Include filter accepts ([47752b2](https://github.com/flanksource/clicky/commit/47752b25f331fc39b9da8758fa4f9352e195b95a))


### 🐛 Bug Fixes

* **aichat:** offer served-only operations as chat tools ([a6ebf2e](https://github.com/flanksource/clicky/commit/a6ebf2e0c38530eb139f29c268639ca367926cfc))
* **entity:** mount deferred subcommands into every generated root ([a40b6e7](https://github.com/flanksource/clicky/commit/a40b6e7d166ece33373c34f9cb09af64921766da))
* **mcp:** refuse two commands that resolve to the same tool name ([e8117a0](https://github.com/flanksource/clicky/commit/e8117a0ef5a711a7678265937f17a088a88b9827))
* **rpc:** isolate per-call working directory flag from shared Cobra state ([7228807](https://github.com/flanksource/clicky/commit/72288072ded466fd57dfb50e23b7c25edc6db2f6))
* **rpc:** keep the root's persistent flags across tool calls ([59659d1](https://github.com/flanksource/clicky/commit/59659d115bcd16ae4e20ddc2dcd9a8105e6e1221))

## [1.21.111](https://github.com/flanksource/clicky/compare/v1.21.110...v1.21.111) (2026-12-11)


### ✅ Tests

* **cache:** make caughtUp generic and sync follower before prewarm test ([8bb377c](https://github.com/flanksource/clicky/commit/8bb377c67bd8f0342ecdda14ab0d9de51d03cff4))


### ✨ Features

* **rpc:** Carry per-call working directory on context instead of shared flag ([3c8e91c](https://github.com/flanksource/clicky/commit/3c8e91c2faf31a71424d2893a8d77a2e58ef2631))


### 🐛 Bug Fixes

* **rpc:** isolate per-call working directory flag from shared Cobra state ([9bb016c](https://github.com/flanksource/clicky/commit/9bb016c5cd7c93897ad26e33bd24e5b4d70984e5))
* **rpc:** keep the root's persistent flags across tool calls ([5cb5af1](https://github.com/flanksource/clicky/commit/5cb5af1e9affadc74aba5538743c61b449e4d85c))

## [1.21.110](https://github.com/flanksource/clicky/compare/v1.21.109...v1.21.110) (2026-12-11)


### ⚠ BREAKING CHANGES

* **cache:** cache.RowsFunc and registry Rows callbacks now take a registry.Request argument in addition to the context; existing implementations must add the parameter.

Claude-Session-Id: 09cf35ef-3d1c-4823-a412-73babf1984eb
* **cache:** registry.RegisterRows and Registry.RegisterChanges are removed. Sources take a context.Context instead of *http.Request, and must be migrated to NewResource(...).Rows(...).Changes(...).RegisterIn or Register.

Also adds Write.ExpireAt (PXAT) to conditional batches, and batch SET rejects it, pointing callers to ConditionalBatch.

Claude-Session-Id: 09cf35ef-3d1c-4823-a412-73babf1984eb

### ♻️ Code Refactoring

* **cache:** move cache registry into registry package and export ChangeFeed.ReadPage ([c516898](https://github.com/flanksource/clicky/commit/c516898612777f270b369b415f9cf5aac01680ec))


### ✅ Tests

* **cache:** wait for the background seed before asserting L0 answers ([ab0ec3c](https://github.com/flanksource/clicky/commit/ab0ec3c22257c3f1c95abcc2904604d42bdc91ae))


### ✨ Features

* **cache:** add adaptive prewarmed L0 tier with ref-based ranking to collection ([df89a5b](https://github.com/flanksource/clicky/commit/df89a5b208ddeab4b0b08cec079c8321bb23fa94))
* **cache:** add an indexed memory store ([b14a296](https://github.com/flanksource/clicky/commit/b14a296acdc30fb359c3d031728fefb81a54d85e))
* **cache:** Add change cursor header, sorted-set ranking, and touched/dropped change kinds ([dc6b455](https://github.com/flanksource/clicky/commit/dc6b455b272fc370c8f167cd5e582a8e82716201))
* **cache:** add indexed write-through collection with changelog follow and entity filters ([8edfb88](https://github.com/flanksource/clicky/commit/8edfb8811b0e4b3c7e24fb89852e728c40a9a132))
* **cache:** add prewarm of highest-ranked records into a collection L0 ([eab72f9](https://github.com/flanksource/clicky/commit/eab72f9c29e415faebd21516fb72ffa3070bdbe7))
* **cache:** add read-through source, write-back L2 and expiry anchors to collection ([20ffb77](https://github.com/flanksource/clicky/commit/20ffb77f12a9ac2273b8feea0064d196a44f5345))
* **cache:** add scope drop, hit counters, and ref-based retention to collection ([486dc89](https://github.com/flanksource/clicky/commit/486dc89604ddfe9fc1aeec73aecfac1c6d2ac193))
* **cache:** add tiered queries and change streams ([098f790](https://github.com/flanksource/clicky/commit/098f790ab24348b9b9fb17b2ba619408c2d9070f))
* **cache:** compile and extend registry filters ([467bc4a](https://github.com/flanksource/clicky/commit/467bc4aaa1b1b4adfe948430d8bc17b9feeda95b))
* **cache:** replace registry row sources with a resource builder and add lookup ([7aa5d49](https://github.com/flanksource/clicky/commit/7aa5d498bd0d5a2d6d89b431c96f8d141d5a5b29))
* **exec:** expose bounded output tails with offsets independent of stream writers ([69d74d8](https://github.com/flanksource/clicky/commit/69d74d8d1b63ee1cda4c8ef164dc71db18a1bdf1))
* **rpc:** tag list search parameters with the search role ([3fb0216](https://github.com/flanksource/clicky/commit/3fb02169314389bf618e53878636d7d3462d63a6))
* **valkey:** add server timing metrics and absolute expiry for conditional writes ([3ce0711](https://github.com/flanksource/clicky/commit/3ce0711ba1274017bffe19f4f105e584f281c16b))


### 🐛 Bug Fixes

* **cache:** decode match filter values once and batch cache head reads ([f7755ff](https://github.com/flanksource/clicky/commit/f7755ff9f059a360dab112c95250ace98a2df63d))
* **cache:** fix memory cache byte accounting and expiry handling during loads and eviction ([18d3b0a](https://github.com/flanksource/clicky/commit/18d3b0a8eef4ff0bc6dbd4db4727eb4faf6f6b28))
* **cache:** fix stale victim eviction when key expires during compute ([deb49de](https://github.com/flanksource/clicky/commit/deb49dee90a64c75c0c00ba5d78ce7ee74e20ccb))
* **cache:** keep decoded snapshots in memory and query typed rows ([e3976b1](https://github.com/flanksource/clicky/commit/e3976b12d44e16690d2ec3a087e6517e119574bb))
* **cache:** return an error from ResourceBuilder.Register instead of panicking ([4a01639](https://github.com/flanksource/clicky/commit/4a01639c0e9d4e394aad639b1990e4792556dd63))
* **deps:** tidy nested modules so the release pin step passes ([ffc912d](https://github.com/flanksource/clicky/commit/ffc912da3c9ff3d45040ca06c05458a73ec393d8))
* **rpc:** keep declared filters named like search as filters ([0169a87](https://github.com/flanksource/clicky/commit/0169a875e1b6cb62f4ed1162fe9fad7523bf4329))


### 📚 Documentation

* **docs:** Add cache guide, Node 24 docs build, and asciinema TUI cast ([913c3be](https://github.com/flanksource/clicky/commit/913c3be55327cab816598c8db1cbbe7fd41b5061))


### 🔧 Maintenance

* update generated and lock files ([53de44d](https://github.com/flanksource/clicky/commit/53de44da0d3f7d8b09e06e121ffc803e1ce5b51d))
* **cache:** merge main and align SWR module pin ([048691d](https://github.com/flanksource/clicky/commit/048691dafa0655d8311633cb8da0ec8b17372b65))
* **deps:** bump dompurify ([590f420](https://github.com/flanksource/clicky/commit/590f420ad65b0b5ba7aceb48cf5fc251d8456ae7))
* **docs:** Remove stale generated how-clicky-works diagram HTML files ([8f158d4](https://github.com/flanksource/clicky/commit/8f158d444be716d866feb8aab5ed8f4e99831561))

## [1.21.109](https://github.com/flanksource/clicky/compare/v1.21.108...v1.21.109) (2026-12-09)


### ♻️ Code Refactoring

* **cache:** consolidate in-memory cache into root package and fix plain log re-rendering ([d63757d](https://github.com/flanksource/clicky/commit/d63757dbc57834c38e8a874b4bbe31f8b204a0f7))


### ✨ Features

* **cache:** add an indexed memory store ([9ed6d72](https://github.com/flanksource/clicky/commit/9ed6d7234ab2742b270cec6e85dcf49f478254c6))


### 🐛 Bug Fixes

* **task:** show all buffered logs for failed tasks ([cf1c1bd](https://github.com/flanksource/clicky/commit/cf1c1bd530d44c1e7e97b07bd5f64c90f1d1c859))

## [1.21.108](https://github.com/flanksource/clicky/compare/v1.21.107...v1.21.108) (2026-12-06)


### ⚡ Performance Improvements

* **docs:** Lazy-load motion features in magicui border-beam and magic-card ([4cb8f63](https://github.com/flanksource/clicky/commit/4cb8f638f04a9c07b373806c594a42adb843c56e))


### ✨ Features

* **cache:** add tiered SWR storage ([f71ade4](https://github.com/flanksource/clicky/commit/f71ade45f05d2ddd0878f635b5a109712e8b4b26))


### 🐛 Bug Fixes

* **cache:** round SWR frame deadline up to exact fractional-millisecond expiry ([a6d3588](https://github.com/flanksource/clicky/commit/a6d35881b2f6f283ee9e017d052af45d19c45f20))

## [1.21.107](https://github.com/flanksource/clicky/compare/v1.21.106...v1.21.107) (2026-12-06)


### 🐛 Bug Fixes

* **tree:** don't truncate labels when output isn't a terminal ([2b4f3f1](https://github.com/flanksource/clicky/commit/2b4f3f19cb5ad33028227744732f3dc9427c01c9))
* **valkey:** make the per-operation timeout configurable ([6439a7b](https://github.com/flanksource/clicky/commit/6439a7b8a680e8ace960dc48f125db5acb9c3514))

## [1.21.106](https://github.com/flanksource/clicky/compare/v1.21.105...v1.21.106) (2026-12-06)


### ✨ Features

* **remote:** follow background task runs started by remote commands ([f152f48](https://github.com/flanksource/clicky/commit/f152f48815e7a89528f5a3567fcb6cf280a85892))
* **rpc:** upload single-file inputs as multipart for remote execution ([14924a5](https://github.com/flanksource/clicky/commit/14924a5efa098dc5c948e9414ca9b50e6bdeaefc))

## [1.21.105](https://github.com/flanksource/clicky/compare/v1.21.104...v1.21.105) (2026-12-06)


### ✨ Features

* **remote:** run CLI commands on a logged-in server over the executor routes ([fca54c5](https://github.com/flanksource/clicky/commit/fca54c5334a1a42861eca7b0cf15086a7264031f))

## [1.21.104](https://github.com/flanksource/clicky/compare/v1.21.103...v1.21.104) (2026-12-05)


### ✨ Features

* **entity:** add declarable placeholder hint to lookup filters ([5c4646a](https://github.com/flanksource/clicky/commit/5c4646aea48bc9262439dae89d5a67b01541a229))

## [1.21.103](https://github.com/flanksource/clicky/compare/v1.21.102...v1.21.103) (2026-12-04)


### ✨ Features

* **docs:** Add Flanksource night landing page with facet diagrams and Magic UI ([68b0990](https://github.com/flanksource/clicky/commit/68b09907b7a9ca1a9544a1ce2a0faee857d73ced))

## [1.21.102](https://github.com/flanksource/clicky/compare/v1.21.101...v1.21.102) (2026-12-01)


### ✨ Features

* **api:** add ns and us column units and char-based column max width ([c218081](https://github.com/flanksource/clicky/commit/c218081d59e2555ee207d7b286b7ebcfd236ecca))
* **formatters:** Propagate MaxWidthChars to clicky table columns ([5b0850f](https://github.com/flanksource/clicky/commit/5b0850fb1552ab3136012fbe2f876074da344a5e))
* **prompt:** add runtime, page and files fields to prompt snapshots ([2070996](https://github.com/flanksource/clicky/commit/207099695128ecd9c9c680da3aa78b5298a34e43))
* **rpc:** add timings observer hook with otel span bridge ([b31bd94](https://github.com/flanksource/clicky/commit/b31bd94a3c5e411aea70e7f9f951004c6169572c))
* **schemaform:** add argument options and fit long select lists to terminal ([5abc897](https://github.com/flanksource/clicky/commit/5abc897ee26dfd90a1e5e140993ccb039527cd0c))


### 🐛 Bug Fixes

* **deps:** tidy nested modules after the otel sdk v1.47.0 bump ([8ae5709](https://github.com/flanksource/clicky/commit/8ae57091dfad334846d7c15dbc4bc85c4bfc88d7))
* **entity:** render a rich error joined with a command's partial result ([fb4ba6c](https://github.com/flanksource/clicky/commit/fb4ba6c1d84f1fe77e5cee1dd528e06c3c53c0ee))
* **format:** let explicit format selectors override request format in mergeOptions ([8784471](https://github.com/flanksource/clicky/commit/87844717d4667dc8e04ef89ba2ebf7e8c668f84c))
* **format:** Resolve format options from the request context instead of process defaults ([72a09ba](https://github.com/flanksource/clicky/commit/72a09ba344293f026f17a82dd4191e3560e2f551))


### 🔧 Maintenance

* **deps:** bump go.opentelemetry.io/otel/sdk ([9ca0669](https://github.com/flanksource/clicky/commit/9ca066907150b7e35149de9542a7206c4a076f65))

## [1.21.101](https://github.com/flanksource/clicky/compare/v1.21.100...v1.21.101) (2026-11-25)


### ✨ Features

* **api:** add column grow, colored help, and literal code styling ([6d05274](https://github.com/flanksource/clicky/commit/6d05274833b45a82aaae39b38e29239a6cf93cd2))


### 🐛 Bug Fixes

* **api:** Fix chroma pre class, alpha hex colours, and help shortcut wrapping ([5587d49](https://github.com/flanksource/clicky/commit/5587d493f69fc436742702685a2ff4b4db965d3e))

## [1.21.100](https://github.com/flanksource/clicky/compare/v1.21.99...v1.21.100) (2026-11-22)


### 🐛 Bug Fixes

* **entity:** render structured errors from bulk action commands ([c6b9330](https://github.com/flanksource/clicky/commit/c6b933080a87d8763b6e6edcac036163b58776d6))

## [1.21.99](https://github.com/flanksource/clicky/compare/v1.21.98...v1.21.99) (2026-11-22)


### ⚠ BREAKING CHANGES

* **deps:** consumers importing github.com/flanksource/gomplate/v3 or github.com/google/cel-go must switch to gomplate/v4 and cel.dev/cel-go.

Claude-Session-Id: cd49c5e0-4ae9-4347-9830-9badc3d2b9a7

### ✨ Features

* **rpc:** add AnnotateRoutePath and render nil flag values as null ([c317e40](https://github.com/flanksource/clicky/commit/c317e403f8b6b75989f8098c5084cc8ecc5b6fb4))
* **schemaform:** add icon, badges and group fields to lookup options ([df22192](https://github.com/flanksource/clicky/commit/df221925f6259fe119fc11a751857f7270d43701))
* **sse:** add resumable cursor support to sse hub subscriptions ([c89f97d](https://github.com/flanksource/clicky/commit/c89f97d2fe09c9797e219c3600e2caffa0a08291))


### 🐛 Bug Fixes

* **tui:** fix table column sizing to use content widths and honor character limits ([6b64a90](https://github.com/flanksource/clicky/commit/6b64a90d7422bf2305de1f588d24cd6ff58b97f4))
* **valkey:** Keep valkey store commands cancellable and retry transport deadlines ([7754018](https://github.com/flanksource/clicky/commit/7754018466e18f377fc124c3b7c879d488f0ac83))


### dependency

* **deps:** Bump dependencies and migrate cel-go and gomplate to v4 ([8caeee5](https://github.com/flanksource/clicky/commit/8caeee5c7ab3cbfb2e33ed27436861dfad450f1a))

## [1.21.98](https://github.com/flanksource/clicky/compare/v1.21.97...v1.21.98) (2026-11-20)


### 🐛 Bug Fixes

* **exec:** end a generation's task run when a stop or restart beats its process ([69060a7](https://github.com/flanksource/clicky/commit/69060a75c645d2d0d9e9eefcce2274ee99a34f37))

## [1.21.97](https://github.com/flanksource/clicky/compare/v1.21.96...v1.21.97) (2026-11-18)


### 🔧 Maintenance

* **deps:** bump the go_modules group across 4 directories with 1 update ([26f9bf2](https://github.com/flanksource/clicky/commit/26f9bf23aad41c0dba9804fbf28f13422d719e72))

## [1.21.96](https://github.com/flanksource/clicky/compare/v1.21.95...v1.21.96) (2026-11-17)


### 🔧 Maintenance

* **deps:** bump github.com/xuri/excelize/v2 ([8c4b407](https://github.com/flanksource/clicky/commit/8c4b407889019652dcc437778711c126087f1eed))

## [1.21.95](https://github.com/flanksource/clicky/compare/v1.21.94...v1.21.95) (2026-11-12)


### ⚠ BREAKING CHANGES

* **prompt:** prompt answers no longer fall back to X-Prompt-User or the remote address; applications must call SetIdentity to attribute answers.

The same change publishes array element schemas so typed repeatable flags expose items while opaque JSON arrays stay untyped, reopens task group ancestors when descendant work arrives, and clears a reused process's creation time when a run fails before launch.

Gavel-Issue-Id: 2443f58f-5605-4efc-8dda-e09f88940af8
Claude-Session-Id: 01a1babf-1657-7f72-8cd8-46affaab64ae
* **task:** TaskSnapshot.Duration and ExecTaskDetails.Duration are now
methods, not serialized fields; JSON consumers derive durations from
startedAt/finishedAt (started/finished for exec details).

Claude-Session-Id: b9c3ace7-7521-44c5-b3a4-b61a4abf69c4

### ⚡ Performance Improvements

* **sse:** flush a hub sub's burst of frames once ([a90a9d8](https://github.com/flanksource/clicky/commit/a90a9d8efb3828197d8e66788b3e326e89d1cf8e))


### ✨ Features

* add exec and task observers for process and status events ([d349418](https://github.com/flanksource/clicky/commit/d3494184fe3dd73e5ac9e2632281e36397a56357))
* preserve flag schema metadata and sample worker pool gauges ([91e7973](https://github.com/flanksource/clicky/commit/91e7973e340241699ba235482f7447c374eb82e1))
* **api:** support conditional schema validation and null-aware table filters ([d49ffb3](https://github.com/flanksource/clicky/commit/d49ffb3beaec9bb20174c41bea467f365f934305))
* **prompt:** record answerer identity on resolved prompts ([cd499c9](https://github.com/flanksource/clicky/commit/cd499c9d5176588e57f17493d0d7cd5e17125309))
* **task:** add nested task groups with parent lifecycle propagation ([d57a0a3](https://github.com/flanksource/clicky/commit/d57a0a3ab684b22a9659029b3bb0d817166a58a7))
* **task:** add session references and live session streaming to task runs ([715b941](https://github.com/flanksource/clicky/commit/715b94167d36e220156d43633729068568acd1bc))
* **task:** expose structured progress metrics and task labels ([16df62c](https://github.com/flanksource/clicky/commit/16df62c7f26a3586f8e67040d0a5e53e1072d295))
* **task:** stream timestamps only, with log deltas and keepalives ([e52ac75](https://github.com/flanksource/clicky/commit/e52ac7531513d81dfd79ce787b79d9bb3eac5568))
* **telltale:** add telltale and gops observability module for clicky processes ([f451828](https://github.com/flanksource/clicky/commit/f451828c58b8e65c561b9c9abe8ed4d3092da71b))
* **tui:** Add reusable terminal table model with stable selection and frozen detail ([ce600ce](https://github.com/flanksource/clicky/commit/ce600ced277cea502b31ff98c221723c98e38f19))


### 🐛 Bug Fixes

* bind structured action inputs ([82c625d](https://github.com/flanksource/clicky/commit/82c625dea6f047e60e06af8ef6259d8755624415))
* fix JSON flag encoding, allOf validation, and command masking across packages ([9e1269a](https://github.com/flanksource/clicky/commit/9e1269a6aa196a11568c368bb7afbc6a730990e4))
* omit empty type for untyped JSON flags in tool and response schemas ([73f812d](https://github.com/flanksource/clicky/commit/73f812dace3a43203dcb0d129394cf22b596a80d))
* **api:** Stream empty prompt listings as empty array in SSE handler ([38924aa](https://github.com/flanksource/clicky/commit/38924aaa069b904aca01a5737af82c1fe7bf0496))
* **format:** avoid waiting on global tasks from within a task context ([6688bf6](https://github.com/flanksource/clicky/commit/6688bf6a361566430e06650a75a5330f583ff642))
* **rpc:** resolve action-level filter refs in OpenAPI and RPC arguments ([ff91249](https://github.com/flanksource/clicky/commit/ff9124924adef3c4592bd78603fbb5065735c62a))
* **task:** expose context progress and separate queue timing ([5946add](https://github.com/flanksource/clicky/commit/5946add59950aee52f04ec4d9892fc5fb9079663))
* **task:** Stabilize task snapshot log sequences for resumable streams ([8d465f5](https://github.com/flanksource/clicky/commit/8d465f555dcad88f567ef629478385d108f96353))
* **telltale:** bump telltale/sdk to v0.0.3 so its capture transport unwraps for commons v1.64.1 TLS config ([2359a17](https://github.com/flanksource/clicky/commit/2359a17b6d6093bfc7d7f896baf61f366ec4fe55))


### 📚 Documentation

* **docs:** relocate agent skills to .agents and document removal of embedded task UI ([c4d7b1f](https://github.com/flanksource/clicky/commit/c4d7b1f0538a8160567c2b88b36f289ea2dc83c9))


### 📦 Build System

* bump golangci-lint to v2.15.0 and fix its new findings ([8471121](https://github.com/flanksource/clicky/commit/8471121d0496eb2b0983b3bfefdb7d3d891468d6))


### 🔧 Maintenance

* **deps:** bump commons to v1.64.1 for buffered logger seq tracking ([751d315](https://github.com/flanksource/clicky/commit/751d3150d06d4d8e5ac70143a3d5e643dcf299e0))
* **examples:** tidy example modules for commons v1.64.1 ([36ed5fb](https://github.com/flanksource/clicky/commit/36ed5fb46e1918ca947cd61f662777b3ababc9bb))


### security

* **prompt:** require trusted identity callback to attribute prompt answers ([be5c6b9](https://github.com/flanksource/clicky/commit/be5c6b9808332b7ee389c2c4fc36ef2d68029d33))

## [1.21.94](https://github.com/flanksource/clicky/compare/v1.21.93...v1.21.94) (2026-11-02)


### ⚡ Performance Improvements

* **api:** bound cell measuring when rendering terminal tables ([74c27a0](https://github.com/flanksource/clicky/commit/74c27a0e7402d4f4f54a7cbf5cf4dacf2e0bf97b))

## [1.21.93](https://github.com/flanksource/clicky/compare/v1.21.92...v1.21.93) (2026-11-02)


### ✅ Tests

* **api:** Update stack trace HTML rendering assertions for font-mono and inline style ([93da097](https://github.com/flanksource/clicky/commit/93da0970251cb51d35856bac092f394c7fac21e8))

## [1.21.92](https://github.com/flanksource/clicky/compare/v1.21.91...v1.21.92) (2026-11-02)


### ✨ Features

* **task:** add weighted task slots and zero-slot supervisor dispatch ([19fcf2e](https://github.com/flanksource/clicky/commit/19fcf2e123c4f8ecd03674f6dacbbc8782f2c340))

## [1.21.91](https://github.com/flanksource/clicky/compare/v1.21.90...v1.21.91) (2026-11-01)


### 🔧 Maintenance

* **deps:** bump the npm_and_yarn group across 1 directory with 7 updates ([39432a7](https://github.com/flanksource/clicky/commit/39432a703bdf31b7747abfab68e59d4a4136ad62))

## [1.21.90](https://github.com/flanksource/clicky/compare/v1.21.89...v1.21.90) (2026-11-01)


### ⚠ BREAKING CHANGES

* **api:** TextTable.HTML() now renders static markup unless Interactive is set, and expandable row details are no longer wrapped in Alpine.js templates.
* **flags:** SpreadsheetReader now takes a SpreadsheetReadOptions argument, so custom readers passed to SetSpreadsheetReader must update their signature.

### ✨ Features

* **flags:** add worksheet selection and optional bool flag support ([0e89268](https://github.com/flanksource/clicky/commit/0e89268377a5800043bbe1723199f60f524e676d)), closes [#2](https://github.com/flanksource/clicky/issues/2)
* **metrics:** add batched metrics series stream with SSE snapshot and append frames ([ce6e5bb](https://github.com/flanksource/clicky/commit/ce6e5bb6aa2fbe888671ca13895d0639198e12c0))
* **task:** attribute prompts to the running task and list them on its snapshot ([76a4b44](https://github.com/flanksource/clicky/commit/76a4b44de4a16130091f9274626635250f609baa))


### 🐛 Bug Fixes

* **api:** fix escaping and rendering parity across HTML, Markdown, and terminal output ([7d79d0c](https://github.com/flanksource/clicky/commit/7d79d0c7536b2cebc8a1d4e2d105012e8f620892))
* **task:** enforce lowered max concurrency by gating worker dispatch ([69c0478](https://github.com/flanksource/clicky/commit/69c047804d7595fcf6924a826535999f8237eeda))
* **task:** wake a group's waiting member when a permit frees instead of polling ([786bfcf](https://github.com/flanksource/clicky/commit/786bfcf494ea8a188884ab1eecfe50684664007f))


### 🔧 Maintenance

* bump deps ([ef0dd6d](https://github.com/flanksource/clicky/commit/ef0dd6d208c308d39b9ab8534b525565d5ff2b49))
* **task-ui:** remove embedded task-ui web bundle and its CI rebuild workflows ([b030a43](https://github.com/flanksource/clicky/commit/b030a4300823352bff4f20360f63ff2355632b90))

## [1.21.89](https://github.com/flanksource/clicky/compare/v1.21.88...v1.21.89) (2026-10-30)


### 🐛 Bug Fixes

* **rpc:** keep every value of a repeated query parameter and reject a repeated scalar ([0d54b83](https://github.com/flanksource/clicky/commit/0d54b83c0827b462186e7c20e84e9ba9153bb9c0))

## [1.21.88](https://github.com/flanksource/clicky/compare/v1.21.87...v1.21.88) (2026-10-28)


### ✨ Features

* **task:** add resumable retry with operator decision hook ([38a1152](https://github.com/flanksource/clicky/commit/38a11521eebf4bfe354719d8b010f0754a87f35b))

## [1.21.87](https://github.com/flanksource/clicky/compare/v1.21.86...v1.21.87) (2026-10-27)


### ✨ Features

* **exec:** add process-wide observers for exec start and exit events ([54abd52](https://github.com/flanksource/clicky/commit/54abd524ae101d378d5b964eff18cf25ba4fdbc4))

## [1.21.86](https://github.com/flanksource/clicky/compare/v1.21.85...v1.21.86) (2026-10-27)


### 🐛 Bug Fixes

* **exec:** set WaitDelay for timed runs so orphaned descendants cannot block ([caeba5c](https://github.com/flanksource/clicky/commit/caeba5cfd95731d1a9d248e74d3ac1bfbcc6f00d))

## [1.21.85](https://github.com/flanksource/clicky/compare/v1.21.84...v1.21.85) (2026-10-27)


### ✨ Features

* support cancellable and authorized report tasks ([b47222a](https://github.com/flanksource/clicky/commit/b47222aaee982c99a449bb1c3a8a2012b1a7b789))

## [1.21.84](https://github.com/flanksource/clicky/compare/v1.21.83...v1.21.84) (2026-10-27)


### ⚠ BREAKING CHANGES

* optional-id collection actions no longer declare `id` in the request body schema; send it as ?id= instead.

### ✨ Features

* add custom formatter content types and route optional ids as query positionals ([6197ffc](https://github.com/flanksource/clicky/commit/6197ffc03de352f540ff5aa7b8774531c5014cab))
* **api:** inline-styled stack trace HTML and fenced Markdown for email-safe copies ([25503a1](https://github.com/flanksource/clicky/commit/25503a184e0858ad1b90186a134445cf65a5a76f))

## [1.21.83](https://github.com/flanksource/clicky/compare/v1.21.82...v1.21.83) (2026-10-25)


### ⚠ BREAKING CHANGES

* **flags:** @http(s) and .xlsx file references fail unless the binary calls
urlfetch.Use() or excel.Use(). NewCELEngine now takes cel.EnvOption extras instead
of bundling gomplate functions. Help section titles changed (e.g. "Logging:"
replaces "Logging flags:").

Claude-Session-Id: 1119232f-07be-4e85-b3e4-581b0d241731
* **api:** applications that use --filter, TableRows/TreeNode, or the
excel/pdf formats must call celfilter.Use() (or gomplatefilter.Use()),
excel.Use(), and pdf.Use() at startup. ExcelFormatter, ExcelWorkbook, ExcelSheet,
FormatManager.Excel/ExcelToFile/ExcelExport/Pdf/HTMLPDF, and PrettyMixin are
removed. Use excel.Formatter, excel.Workbook, and excel.Sheet instead.

Claude-Session-Id: 1119232f-07be-4e85-b3e4-581b0d241731
* repeatable flags with a default now emit a JSON array default in the RPC schema instead of the pflag string form "[a,b]". Clients that parsed the string must accept an array.

Claude-Session-Id: 1119232f-07be-4e85-b3e4-581b0d241731
* **ai:** the ai package is removed. Imports of github.com/flanksource/clicky/ai
and its cache subpackage (including ai.NewAgentManager, ai.DefaultConfig,
ai.BindFlags, ai.ExecutePromptTyped, and ai.CleanupJSONResponse) will no longer compile.
The --agent, --ai-* and related flags are no longer registered by BindFlags.

Claude-Session-Id: 1119232f-07be-4e85-b3e4-581b0d241731

### ♻️ Code Refactoring

* **ai:** remove ai package with agents, response cache, and cost tracking ([259e0f8](https://github.com/flanksource/clicky/commit/259e0f8e13e114aa22160bd0b7791dbde8812404))
* **api:** make CEL filter engine and Excel/PDF formats opt-in via Use() registration ([5252a5a](https://github.com/flanksource/clicky/commit/5252a5ab8b7f34c7abaf6f23786ccb3bb2095679))
* **flags:** make URL and spreadsheet file readers opt-in via registration ([33cd089](https://github.com/flanksource/clicky/commit/33cd0890955ce0b69b0744281c3688d44cde2237))


### ✅ Tests

* **schemaform:** add conditionals and listeners fixtures plus example clihelp schema ([9994983](https://github.com/flanksource/clicky/commit/9994983b67e88a7e2e5a3af15ed7e0c851efc361))


### ✨ Features

* add --timings report and split exec Run into focused steps ([b4ad7eb](https://github.com/flanksource/clicky/commit/b4ad7ebecad38691806fad1800ba34bb8225bbbf))
* add clicky logo kit and document interactive forms and grouped CLI help ([26c4a04](https://github.com/flanksource/clicky/commit/26c4a049e16bc24342259335276abdd8011ab52d))
* add grouped CLI help, interactive flag forms, and entity id completion ([5dd7d44](https://github.com/flanksource/clicky/commit/5dd7d44ee967b879ccf5ba8c8cb61784d72f7ae8))
* **flags:** support literal repeated string values ([9e6dc29](https://github.com/flanksource/clicky/commit/9e6dc292f3152db25e2c16f748beae0d461948d7))
* **formatters:** add NoColor option to format manager for non-terminal output ([c160188](https://github.com/flanksource/clicky/commit/c160188b484fb88499aeb5d45cee91865bc2da87))
* **schemaform:** add interactive JSON Schema forms and a -i flag for commands ([7436670](https://github.com/flanksource/clicky/commit/7436670dd4b6a28117e42a35faa68c44229e66e2))
* **task:** add planned steps and expose dependency and timing in task snapshots ([17dfe67](https://github.com/flanksource/clicky/commit/17dfe6789f1f0f31fe3a6d4fdc1058d7695122ba))
* **task:** retry by error identity and share backoff with non-task callers ([c22033b](https://github.com/flanksource/clicky/commit/c22033bd4a3f0437afd919520f0eb4446eff635d))


### 🐛 Bug Fixes

* **api:** preserve authored colors and styles in heading ANSI output ([da1ef00](https://github.com/flanksource/clicky/commit/da1ef00c9788eee9188e0d64842ffc8bda5fdd91))
* **exec:** expose attached process details ([5841254](https://github.com/flanksource/clicky/commit/5841254dce3f04d159c4ec1f78672b563d175f3d))
* **exec:** finish deliberately stopped background processes as success ([77e7ea2](https://github.com/flanksource/clicky/commit/77e7ea2b354ff9d2826fb50c35629deab4c9585b))
* **process:** record unreadable process disk I/O as ioError instead of failing snapshot ([503c6ca](https://github.com/flanksource/clicky/commit/503c6ca55f0dda9714ec17e8619e5dcbf2133ef0))
* **rpc:** deliver named positional arguments as args instead of flags ([17a2f1f](https://github.com/flanksource/clicky/commit/17a2f1ffcc2f25b7717799ea123e7709ab39b84d))
* **rpc:** disable ANSI color codes in swagger formatted responses ([90151b8](https://github.com/flanksource/clicky/commit/90151b82e509c414d8bbbd6be45211adfb49867c))
* **task:** stop retries after context cancellation and ignore zero task start times ([f35ab3a](https://github.com/flanksource/clicky/commit/f35ab3a3609038c588d46626d4da64d679b401df))


### 🔧 Maintenance

* update generated and lock files ([f9fa690](https://github.com/flanksource/clicky/commit/f9fa69045a02c1cf2de249131dace495b30b9711))

## [1.21.82](https://github.com/flanksource/clicky/compare/v1.21.81...v1.21.82) (2026-10-18)


### 🐛 Bug Fixes

* **entity:** preserve existing Access-Control-Expose-Headers when setting CORS ([b269b7e](https://github.com/flanksource/clicky/commit/b269b7ef005fdfc0d6113e4b512b9efb082a0027))

## [1.21.81](https://github.com/flanksource/clicky/compare/v1.21.80...v1.21.81) (2026-10-18)


### ⚠ BREAKING CHANGES

* **format:** PrintAndWriteSinks now returns an error and callers must check it. Combining --format with legacy boolean format flags (e.g. --format json --csv) is now an error.
* **api:** TableRows returns an error when the filter expression does not evaluate to a boolean.
Adds cel-go and its transitive modules to the uber_demo and valkey go.mod/go.sum files.
* **process:** Environment now takes EnvironmentOptions. Descriptors takes variadic pids and returns map[int][]Descriptor. parseSnapshot now returns an error, and Discover propagates malformed ps output as an error.

### ✨ Features

* **api:** add typed CEL row filtering for map rows ([023cf17](https://github.com/flanksource/clicky/commit/023cf17e6dd08413e08780691632b7db7574fb0f))
* **format:** validate format specs up front and propagate sink errors ([03419af](https://github.com/flanksource/clicky/commit/03419af38d517c013c4aa8e854d15c39ad5e6faf))
* **process:** add cumulative CPU time, interval CPU%, and batched lsof to process ([48fb32e](https://github.com/flanksource/clicky/commit/48fb32e879a1816fa81274fe8ee2ff461df8def6))

## [1.21.80](https://github.com/flanksource/clicky/compare/v1.21.79...v1.21.80) (2026-10-16)


### 🐛 Bug Fixes

* **task:** admit serial-group members in FIFO submission order ([1b24f81](https://github.com/flanksource/clicky/commit/1b24f8102fa82bdf78d1bed28839d18a2c8985d2))

## [1.21.79](https://github.com/flanksource/clicky/compare/v1.21.78...v1.21.79) (2026-10-15)


### ⚠ BREAKING CHANGES

* children started with WithProcessGroup no longer share the caller's session or controlling terminal. Callers that relied on /dev/tty must add WithControllingTerminal.

### ✨ Features

* add session isolation for process groups, descriptor listing, and task progress bars ([41a234b](https://github.com/flanksource/clicky/commit/41a234bc5795c1184afe3a9783baeb19d17af8df))

## [1.21.78](https://github.com/flanksource/clicky/compare/v1.21.77...v1.21.78) (2026-10-15)


### ⚠ BREAKING CHANGES

* **task:** timeouts start at execution rather than creation, so tasks that previously timed out while queued now get their full budget. WithTaskTimeout no longer behaves differently from WithTimeout.
* Load no longer aborts on the first invalid schedule, and ExtractRequestFromHTTP returns a non-nil request alongside missing-parameter errors.

Gavel-Issue-Id: 4a8ef193-681e-4114-a241-d363a63e3bff
Claude-Session-Id: 1a7195e4-dc74-58a3-9c86-6cf2e49d8219
* **rpc:** ExtractRequestFromHTTP no longer returns an error for missing required query parameters; validation now happens downstream.
The pretty-help e2e test now forces color, since its stdout buffer is not a terminal.

### ✨ Features

* **exec:** support process runtime resource limits ([b8ec08b](https://github.com/flanksource/clicky/commit/b8ec08b42b1ccd50e6be33296f9615381c87b3f8))
* **flags:** Accept local file references under any of several roots ([4e9f17c](https://github.com/flanksource/clicky/commit/4e9f17c59ba293237e94be66daf1ad8487f3f3b5))
* **rpc:** support multi-target operation schedules ([3079fb3](https://github.com/flanksource/clicky/commit/3079fb34bd14842b90acdc955c66148115f4fd7c))
* **schedule:** add concurrency limit to operation schedules and runs ([366ece9](https://github.com/flanksource/clicky/commit/366ece9fbaba150d71072fbc306b3b8610d7e17b))


### 🐛 Bug Fixes

* report niceness launcher failures and reap descendants after CPU limit breaches ([6063fb7](https://github.com/flanksource/clicky/commit/6063fb70846b44228894d0530b881d33f06bf96a))
* **color:** keep logger colour when stdout is redirected ([24638ea](https://github.com/flanksource/clicky/commit/24638ea7470db62c36421caa4f93d51bfd45d487))
* **process:** exclude the ps subprocess from discovered process snapshots ([83c4deb](https://github.com/flanksource/clicky/commit/83c4debe256794bbb5a26d20b0b9fe6115fa787c))
* **rpc:** mark required flag parameters and drop HTTP required-query check ([d3681a9](https://github.com/flanksource/clicky/commit/d3681a9b6dce43e2916fb81d0e1b5a312d5be290))
* **task:** start task timeout budget at execution and cut off expired group members ([edebd2a](https://github.com/flanksource/clicky/commit/edebd2aaa7e07ef00dffecdee6991d17bbd1db1e))

## [1.21.77](https://github.com/flanksource/clicky/compare/v1.21.76...v1.21.77) (2026-10-12)


### ✨ Features

* **task:** add WithNoRender group option to keep tasks off the terminal ([d655f83](https://github.com/flanksource/clicky/commit/d655f83bec59f767c78430f1b6ac78a5e29c24d0))

## [1.21.76](https://github.com/flanksource/clicky/compare/v1.21.75...v1.21.76) (2026-10-08)


### ♻️ Code Refactoring

* replace deprecated reflect.Ptr with reflect.Pointer ([43bfebc](https://github.com/flanksource/clicky/commit/43bfebcc46dc9a3ef503c9838c217e708812d850))


### ✨ Features

* **sse:** add server-sent events package with streaming, snapshots, and multiplexing ([9a93755](https://github.com/flanksource/clicky/commit/9a93755b0dad556aa34066fa66a68790bca94598))


### 🐛 Bug Fixes

* **sse:** bound wait time for sub handlers ignoring cancellation ([7ba4645](https://github.com/flanksource/clicky/commit/7ba464534d7155b1d6f6c609f622c0446108a4c9))
* **sse:** clear write deadline and add security headers to stream handlers ([7115a5f](https://github.com/flanksource/clicky/commit/7115a5f65d03aa55920ee68522f030827b4bb7f8))
* **sse:** marshal error payload before writing HTTP status header ([8246d32](https://github.com/flanksource/clicky/commit/8246d32ad0d3070b24c8f53fb8174f4ee68384cc))

## [1.21.75](https://github.com/flanksource/clicky/compare/v1.21.74...v1.21.75) (2026-10-05)


### 🐛 Bug Fixes

* keep partial results when action handlers fail ([ffae94d](https://github.com/flanksource/clicky/commit/ffae94d0ec5139261747b6df7f185b255c1053fc))

## [1.21.74](https://github.com/flanksource/clicky/compare/v1.21.73...v1.21.74) (2026-10-05)


### ✨ Features

* **output:** add progressive LLM list rendering ([5ea9f86](https://github.com/flanksource/clicky/commit/5ea9f86c6ce54d9f419bb858e0e54d8bd8da6353))

## [1.21.73](https://github.com/flanksource/clicky/compare/v1.21.72...v1.21.73) (2026-10-01)


### ♻️ Code Refactoring

* extract platform-specific shutdown signals to separate files ([0810427](https://github.com/flanksource/clicky/commit/08104272a1f0b1c158ce80d03f693cb68612baea))


### ✨ Features

* Add task and group identity deduplication with Steps support ([bcd95f9](https://github.com/flanksource/clicky/commit/bcd95f9a29a0a826b9e609b7f92f151b97a3da4d))
* **entity:** Add DeleteWithFlagsAndContext for typed delete operations with results ([d40d0de](https://github.com/flanksource/clicky/commit/d40d0de8f61e5b62585ed613100607e07ad9ece0))

## [1.21.72](https://github.com/flanksource/clicky/compare/v1.21.71...v1.21.72) (2026-09-29)


### ✨ Features

* **entity:** Preserve hint and context in structured error responses ([694caa3](https://github.com/flanksource/clicky/commit/694caa3ca05639b88dfd063d76b82c0de934f0b7))

## [1.21.71](https://github.com/flanksource/clicky/compare/v1.21.70...v1.21.71) (2026-09-25)


### ✨ Features

* **entity:** track positional args support via command annotations ([55c873b](https://github.com/flanksource/clicky/commit/55c873be67e04ccf0bd8284a7d16ecaffeafe457))

## [1.21.70](https://github.com/flanksource/clicky/compare/v1.21.69...v1.21.70) (2026-09-24)


### ♻️ Code Refactoring

* reduce external dependencies and enable wasm builds ([b8061a1](https://github.com/flanksource/clicky/commit/b8061a1c49718261deff14e3061d22b0845abb27))


### ✨ Features

* **aichat:** Add ID-only bulk action support with float64 flag binding ([251cb24](https://github.com/flanksource/clicky/commit/251cb242cd688ed78a6f01975becfb582c283882))
* **api:** Add DefaultHidden column attribute for optional column visibility ([682ec05](https://github.com/flanksource/clicky/commit/682ec059b4bc49888fee84d3608e160059372cab))
* **build:** Add WASM support with browser-safe renderer tests and dependency validation ([725c2dc](https://github.com/flanksource/clicky/commit/725c2dc242ede879d9aa6d90c5850b6e465dbda6))
* **lint:** Add source excerpt display for lint violations ([29f5707](https://github.com/flanksource/clicky/commit/29f57079be5ba3714d7bf90fb8257337d84f97ed))


### 🐛 Bug Fixes

* **entity,flags:** declare update tool id and reject unparseable flag defaults ([6c69ed5](https://github.com/flanksource/clicky/commit/6c69ed5e833bf7db1e9a0a97dac2e824053ac38d))
* **entity:** reject update body id that conflicts with positional id ([b62b363](https://github.com/flanksource/clicky/commit/b62b3630e533620b26c748a35d8b76b2e774f916))
* **lint:** declare --source and --source-lines lint CLI options ([9b43845](https://github.com/flanksource/clicky/commit/9b43845d007ae7b0696e0d4b4590172b36cd879c))
* **lint:** load source only for displayed locations and align caret on tabs ([494f293](https://github.com/flanksource/clicky/commit/494f293f717c1b5e99874ade92a5de477fbb0236))

## [1.21.69](https://github.com/flanksource/clicky/compare/v1.21.68...v1.21.69) (2026-09-22)


### ✨ Features

* **entity:** support route overrides for CRUD operations ([#201](https://github.com/flanksource/clicky/issues/201)) ([c4af33e](https://github.com/flanksource/clicky/commit/c4af33e7978580809c7e08b724df367b22f20c98))

## [1.21.68](https://github.com/flanksource/clicky/compare/v1.21.67...v1.21.68) (2026-09-22)


### ✨ Features

* add declared routing and better operation metadata ([bd29c58](https://github.com/flanksource/clicky/commit/bd29c5871da41c4900af13fac17e2c5b15556a0a))


### 🔧 Maintenance

* go mod tidy for valkey ([001b84e](https://github.com/flanksource/clicky/commit/001b84e3f78470032cf52ae718dcf8eb0b47f2c6))

## [1.21.67](https://github.com/flanksource/clicky/compare/v1.21.66...v1.21.67) (2026-09-18)


### ✅ Tests

* add formatters and task tests for zero values and group reopening ([bb6e896](https://github.com/flanksource/clicky/commit/bb6e8967646dc1c70bc17c04bccb660ba39c905d))


### ✨ Features

* Add working directory field to exec task details ([b997495](https://github.com/flanksource/clicky/commit/b997495bfe026273b5e470d205e4cdca7856cd30))
* **api:** add FormatInteger column format for whole number rendering ([a2c7267](https://github.com/flanksource/clicky/commit/a2c7267bd2d77db7e44706a64ad64f7dda9936ce))
* **docs:** add Astro Starlight documentation site ([ceb4d0c](https://github.com/flanksource/clicky/commit/ceb4d0c8455c095ed6c881764322535a4be48392))
* **entity:** Add unit and default operator metadata to filters ([aa6de16](https://github.com/flanksource/clicky/commit/aa6de162e6a3ce98aa0c2cb45880a49202e9459b))
* **flags:** add file reference handler for @file/[@url](https://github.com/url) syntax ([81d159b](https://github.com/flanksource/clicky/commit/81d159ba25ca5031d21c4c18df2bb6e42812889c))


### 👷 CI/CD

* **docs:** build and publish docs site to GitHub Pages ([15b0752](https://github.com/flanksource/clicky/commit/15b07527e450ff5b4764eb887de39cf7689f6e7a))

## [1.21.66](https://github.com/flanksource/clicky/compare/v1.21.65...v1.21.66) (2026-09-17)


### ✨ Features

* **exec:** add fluent process context ([a6c348e](https://github.com/flanksource/clicky/commit/a6c348eeac841a26f019cfe52c868f30485f2f5b))

## [1.21.65](https://github.com/flanksource/clicky/compare/v1.21.64...v1.21.65) (2026-09-15)


### ✨ Features

* add operation scheduling infrastructure with context isolation ([f268a76](https://github.com/flanksource/clicky/commit/f268a76b5c184a8811ff85224da3ce20458c5ef4))
* **api:** Preserve structured code cells and their styling in table rendering ([670e406](https://github.com/flanksource/clicky/commit/670e406c4d156165cc3fe6c68e0ecc3883c2738a))
* **entity:** observe generated commands with operation listeners ([e80315e](https://github.com/flanksource/clicky/commit/e80315e63108ad8ad461cb6cb5681d722903dd73))

## [1.21.64](https://github.com/flanksource/clicky/compare/v1.21.63...v1.21.64) (2026-09-15)


### ✨ Features

* Add operation scheduling support with cron suggestions ([0661c20](https://github.com/flanksource/clicky/commit/0661c204e8a3240e6d1553ec507159e33f4fdc07))
* **api:** Add pixel-based column width and TableCell value/filter separation ([2e7f49f](https://github.com/flanksource/clicky/commit/2e7f49ff0a323c34886e511492cf5d419efc78bc))
* **cache:** add MGet method for efficient multi-key reads ([e6b52fe](https://github.com/flanksource/clicky/commit/e6b52fe2da4a4172f27098e193075978e5edcc1c))

## [1.21.63](https://github.com/flanksource/clicky/compare/v1.21.62...v1.21.63) (2026-09-11)


### ✨ Features

* add per-value row counts to entity lookup responses ([899977d](https://github.com/flanksource/clicky/commit/899977d2cf203f240a823a995195c4cf63cd910d))


### 🐛 Bug Fixes

* Reject negative counts in lookup filter validation ([551d7aa](https://github.com/flanksource/clicky/commit/551d7aa652d4b97b694250971671486159a91173))


### 📦 Build System

* **ci:** Add submodule pinning to release workflow ([cd803ff](https://github.com/flanksource/clicky/commit/cd803ff8b7b96f50dcc9d503dea6c478573f6aa2))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.62 [skip ci] ([9d9b9e3](https://github.com/flanksource/clicky/commit/9d9b9e3ecf73b96142610070d1d4475e5722d0d4))

## [1.21.62](https://github.com/flanksource/clicky/compare/v1.21.61...v1.21.62) (2026-09-10)


### ♻️ Code Refactoring

* **entity:** keep operation listeners passive ([0e796c3](https://github.com/flanksource/clicky/commit/0e796c374f131b3184bcdf590751e8ed33b2091a))


### ✨ Features

* **entity:** observe operations through additive listeners ([05a5e56](https://github.com/flanksource/clicky/commit/05a5e5651fd65fd1b9be89e87ed0489db98bc007))


### 📚 Documentation

* **entity:** clarify borrowed listener results ([3d02975](https://github.com/flanksource/clicky/commit/3d02975e3f0352bbc3475a2158c0ebb091245361))


### 📦 Build System

* **examples:** align entity demo with aichat's Clicky pin ([b84024e](https://github.com/flanksource/clicky/commit/b84024e7a360e66c1d7d96345887d1006a74c3b2))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.61 [skip ci] ([fd00ce9](https://github.com/flanksource/clicky/commit/fd00ce9b509475aea68da451e406ab44e7d69f0f))

## [1.21.61](https://github.com/flanksource/clicky/compare/v1.21.60...v1.21.61) (2026-09-09)


### ⚠ BREAKING CHANGES

* **exec:** OutputSnapshot now includes StdoutOffset and StderrOffset fields; ProcessDetails.Annotations renamed to Metadata with any-type support; SupervisedTaskOptions.Annotations renamed to Metadata.

### ✨ Features

* **exec:** Add process output capture limits and snapshot annotations ([8730efd](https://github.com/flanksource/clicky/commit/8730efd92d6a0d9d394d609b199c6f0840becd36))
* **exec:** Track absolute stream positions for output continuity across restarts ([cbff964](https://github.com/flanksource/clicky/commit/cbff964499de602879f6b6057c1544d094cfe61d))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.60 [skip ci] ([17beb03](https://github.com/flanksource/clicky/commit/17beb0328d62f5ca66c9ba128287c4a9d48be00b))

## [1.21.60](https://github.com/flanksource/clicky/compare/v1.21.59...v1.21.60) (2026-09-08)


### ⚠ BREAKING CHANGES

* **task:** Scheduler Add and Remove now require a context and return errors.

Claude-Session-Id: 1eadaa82-699a-44c2-8b63-f550033a6ffa
* **flags:** Unannotated @file and @url values are now passed through literally.
* **task:** remove the OnBeforeGC callback in favor of the Store interface

### ♻️ Code Refactoring

* **scheduler:** refactor schedule persistence and remove unused runner registry ([b1f3cd7](https://github.com/flanksource/clicky/commit/b1f3cd710c5df446df876862a2eddf39583e64c4))


### ✨ Features

* implement cancellation drain and work progress tracking ([b33eae6](https://github.com/flanksource/clicky/commit/b33eae6df1a77285a50a39c57f5d1bd9411fd405))
* **api:** add opt-in file expansion and bounded process capture ([ccc5a7d](https://github.com/flanksource/clicky/commit/ccc5a7d293dcce13cbe7ab49ba7cba13035bdff9))
* **exec:** Improve process tree termination and force-stop supervised processes ([d4bb829](https://github.com/flanksource/clicky/commit/d4bb82955f8344270060402ab7c2879d83130062)), closes [#123](https://github.com/flanksource/clicky/issues/123)
* **task:** add durable run persistence and schedule orchestration ([2b24ad6](https://github.com/flanksource/clicky/commit/2b24ad632c97dc82b4a51d474240a29b66459d02))
* **task:** add scheduling, durable run persistence, and bounded process capture ([f63cce4](https://github.com/flanksource/clicky/commit/f63cce4a27427eab144d68f59f769555497e703a))


### 🐛 Bug Fixes

* prevent duplicate args and improve file access security ([e5cb68b](https://github.com/flanksource/clicky/commit/e5cb68ba789b89c6c4833377e850e0132fe30b54))
* **aichat:** preserve tool diagnostics and positional arguments ([0ae7e27](https://github.com/flanksource/clicky/commit/0ae7e27332332307cc9de2b47be87c30d6dfd563))
* **task:** fix scheduler group completion and deferred fire tracking ([a6146af](https://github.com/flanksource/clicky/commit/a6146af2d3d11715490fe51aac00f1e7254d9cf7))
* **task:** Harden scheduler persistence and lifecycle handling ([18d4601](https://github.com/flanksource/clicky/commit/18d460182dae5a5b8b51ce080ac9b1eced346e36))


### 👷 CI/CD

* **ci:** Pin Gavel workflow action to v0.0.54 ([290f1e1](https://github.com/flanksource/clicky/commit/290f1e16b8da8183c0784ffb99c96618de460fdc))


### 🔧 Maintenance

* update generated and lock files ([93d7925](https://github.com/flanksource/clicky/commit/93d7925fc2f380098b3c5f3423ef6b6243805f7d))
* **release:** pin sub-modules to v1.21.59 [skip ci] ([e6d1876](https://github.com/flanksource/clicky/commit/e6d1876e5f08daba19a2fe46d78907d14b2da9c0))


### security

* **flags:** Gate file and URL expansion behind explicit field opt-ins ([738bac6](https://github.com/flanksource/clicky/commit/738bac6b0ead30ed01559397e4e28f936778696f))

## [1.21.59](https://github.com/flanksource/clicky/compare/v1.21.58...v1.21.59) (2026-09-02)


### ⚠ BREAKING CHANGES

* **aichat:** CobraToolProviderOptions.Permission callback is removed and
replaced with Policy and Strategies fields. ToolSet() now requires a non-nil
context to scope request values.
* **entity:** Remove automatic verb-based tool safety inference. Entity verbs (list/get/create/update/delete) no longer stamp ReadOnlyHint/DestructiveHint; consumers must supply explicit MCPToolHints for safety semantics.

### ♻️ Code Refactoring

* **aichat:** Move permissions to captain, carry whole operations ([e141c35](https://github.com/flanksource/clicky/commit/e141c356d1794851b9a4bf9f50c79c16fe8eda11))
* **markdown:** split markdown rendering into focused modules ([7167cad](https://github.com/flanksource/clicky/commit/7167cad5b2341fdf25d7212f2abe1ff66fb34220))


### ⚡ Performance Improvements

* **task:** cache completed external run snapshots ([3e8ed60](https://github.com/flanksource/clicky/commit/3e8ed609852a4554a4d01b59d9344dbcc19477ff))


### ✅ Tests

* **cmd:** locate the example fixture without runtime.Caller ([2088167](https://github.com/flanksource/clicky/commit/2088167c7493aaa16fc4bd23fc18338e762944ff))


### ✨ Features

* **api:** add markdown dialect support with options propagation ([873c858](https://github.com/flanksource/clicky/commit/873c85815a8a7d70194240bce5d32b537059331b))
* **api:** Add structured error responses with OpenTelemetry tracing ([afef807](https://github.com/flanksource/clicky/commit/afef8076a19893a2d30f9c246e94809a29129445))
* **entity:** Add comprehensive error responses and action lookup support ([a0ab0a1](https://github.com/flanksource/clicky/commit/a0ab0a1759cba2a77418cc2ad928c0eb7495aa93))
* **flags:** add enum tag support for closed-set flag values ([e4d0cc8](https://github.com/flanksource/clicky/commit/e4d0cc8ae1e64a8b41159ec36ec62f3c7a819834))
* **task:** Add stop control to task groups without explicit controllers ([59c3e20](https://github.com/flanksource/clicky/commit/59c3e2048913b2411e8250f821c7ce0027cb3d27))


### 🐛 Bug Fixes

* **mcp:** honor XDG_CONFIG_HOME when locating the server registry ([ed69784](https://github.com/flanksource/clicky/commit/ed69784c7c81f7ff48cb0dfeac993044b98db1bf))
* **rpc:** keep a classified error's status on the legacy surface ([43aea34](https://github.com/flanksource/clicky/commit/43aea340cbeefe4d78635cefd138d70d6b147f74))


### 📦 Build System

* **aichat:** pin captain v0.0.53 for the tool-strategy API ([0987235](https://github.com/flanksource/clicky/commit/0987235e11e69cb14589661d853cd40567dca3b6))
* **examples:** refresh the entity demo's module pins ([fef09a2](https://github.com/flanksource/clicky/commit/fef09a2f785b7a7eba15db142780780d56622404))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.58 [skip ci] ([03124e1](https://github.com/flanksource/clicky/commit/03124e1e3b1d7a56848a2c9d5d14c8e3362960eb))

## [1.21.58](https://github.com/flanksource/clicky/compare/v1.21.57...v1.21.58) (2026-09-02)


### ✨ Features

* **api:** add opt-in structured RPC error responses ([56c665d](https://github.com/flanksource/clicky/commit/56c665d2b7e3573b5260f84fbb82b744978aab2e))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.57 [skip ci] ([d264e03](https://github.com/flanksource/clicky/commit/d264e03b75a10f1238bb480711a93d1f17406a29))

## [1.21.57](https://github.com/flanksource/clicky/compare/v1.21.56...v1.21.57) (2026-08-23)


### ⚠ BREAKING CHANGES

* **exec:** WithContext now properly cancels in-flight commands and prevents already-canceled contexts from starting. Process.Short() renamed to PrettyShort() and returns api.Textable. Removed legacy Task-based restart/wrapper functions (kept TaskAsTask/RunAsTask). Supervise must now set RestartPolicy=RestartNo when running under RunSupervisedAsTask.

### ♻️ Code Refactoring

* improve table rendering and process lifecycle management ([1a86b05](https://github.com/flanksource/clicky/commit/1a86b0561abd921175afe3e2d8829ecb18451543))
* refactor captain chat settings to use runtime profiles ([8055722](https://github.com/flanksource/clicky/commit/8055722250ed23eb9eb24ead857d757fee39552f))
* refactor verb tool hints to use safety facts instead of permission defaults ([e73028d](https://github.com/flanksource/clicky/commit/e73028df718c2bc1632623fb65c4a34cc98e7031))
* **aichat:** refactor tool permission API from ToolMode to ToolPolicy ([1e305ab](https://github.com/flanksource/clicky/commit/1e305ab70acac2e87e81ab277d93229ab49b2d5c))
* **api:** refactor table cell handling for hidden columns and filtering ([d901d6e](https://github.com/flanksource/clicky/commit/d901d6e4f50a63d40455faa348994e7d5701110e))
* **exec:** split exec into focused modules with proper context cancellation ([83522f5](https://github.com/flanksource/clicky/commit/83522f5a71a73a4bdfc1c65862762231196d5286))


### ✅ Tests

* Remove tool permission test files ([db72878](https://github.com/flanksource/clicky/commit/db728783f435a61dbb272494a71525c6349ff072))


### ✨ Features

* add server-side sorting support for entity lists and tables ([99b4ad9](https://github.com/flanksource/clicky/commit/99b4ad9e218e8dcf7e7f5e6ee10c185733d9d079))
* **task:** Add background task support to prevent wait deadlocks ([6c266bb](https://github.com/flanksource/clicky/commit/6c266bb0c0deed799192d311da04a32b6c692954))


### 🔧 Maintenance

* update dependencies across multiple modules ([131f98b](https://github.com/flanksource/clicky/commit/131f98bca195d5e7a429756f05ee03c1be7fa26b))
* **release:** pin sub-modules to v1.21.56 [skip ci] ([7ad379c](https://github.com/flanksource/clicky/commit/7ad379c9b8bd659a4d501eade197a1f8dd1cdd4f))

## [1.21.56](https://github.com/flanksource/clicky/compare/v1.21.55...v1.21.56) (2026-08-21)


### ✨ Features

* add toon support ([#178](https://github.com/flanksource/clicky/issues/178)) ([301ba17](https://github.com/flanksource/clicky/commit/301ba17ee1b825fb156f5364016712610d6d01ca))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.55 [skip ci] ([cfe0057](https://github.com/flanksource/clicky/commit/cfe0057426942a3494a7bcb80e36607559b764e8))

## [1.21.55](https://github.com/flanksource/clicky/compare/v1.21.54...v1.21.55) (2026-08-11)


### ⚠ BREAKING CHANGES

* **api:** unclassified HTTP failures now return a generic message instead of the underlying error text

Claude-Session-Id: 265660cb-236f-494a-9095-0ba83f484b14
* **api:** commands marked local-only are no longer published as HTTP routes, and affected inferred routes may use corrected HTTP methods.

### ⚡ Performance Improvements

* **rpc:** compress eligible RPC responses ([bc235ef](https://github.com/flanksource/clicky/commit/bc235ef12027afb5b29dd22b90b551660b9e553e))


### ✨ Features

* **api:** add dynamic entity families and paged export responses ([d47d7b8](https://github.com/flanksource/clicky/commit/d47d7b8bb9e8ff79965201a72d2bb742f2774139))
* **entity:** add primary actions and bounded filter lookups ([295e0ba](https://github.com/flanksource/clicky/commit/295e0ba6885edf06bb7af95b0363f6ab8568d5f9))
* **entity:** support entity hierarchy paths and omit failed action data ([32618fb](https://github.com/flanksource/clicky/commit/32618fbd17d1866649b6d73121f68c16bfdfa589))
* **formatters:** add complete tabular exports and compact rendered payloads ([eca2ac1](https://github.com/flanksource/clicky/commit/eca2ac15f8e7bc833785e438af0e2ccb91ef1873))


### 🐛 Bug Fixes

* fix terminal rendering and process output behavior ([f62be17](https://github.com/flanksource/clicky/commit/f62be173c32f919203c9101fd0014041fd8b5731))
* **api:** Harden API, rendering, and terminal edge cases ([3cd4ba5](https://github.com/flanksource/clicky/commit/3cd4ba5938b4ab66fd96a638986b6e0aa0a79ed9))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.54 [skip ci] ([e983395](https://github.com/flanksource/clicky/commit/e9833953a0088c536a1f852c8739c1610f093d2b))

## [1.21.54](https://github.com/flanksource/clicky/compare/v1.21.53...v1.21.54) (2026-08-05)


### ⚠ BREAKING CHANGES

* DynamicFilter.Options and Selected now return errors; update implementations and callers accordingly.
* **entity:** schema-declared filters now use their bound filter key for requests instead of the property name.

Claude-Session-Id: 131441b4-c773-478c-87f4-5f7174a16d4d

### ✨ Features

* Expand RPC schemas and task runtime controls ([49957ea](https://github.com/flanksource/clicky/commit/49957eac923284d21b06018b46b9cc10772c6a6e))
* **api:** Add ANSI text rendering and schema-driven column formatting ([7c8a87a](https://github.com/flanksource/clicky/commit/7c8a87af8c0a19b4a9a370f27d343bc15ba17a0f))
* **entity:** support filters without schema properties ([de65632](https://github.com/flanksource/clicky/commit/de656322b111f205c6732ca70de55df2e44596c8))


### 👷 CI/CD

* **ci:** provide GitHub token to Gavel workflows ([052b907](https://github.com/flanksource/clicky/commit/052b9078283527a563ec664a37626f34ec70ac54))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.53 [skip ci] ([f469e91](https://github.com/flanksource/clicky/commit/f469e911a0b1cb7619eb06a9cff3d678338e2d2f))

## [1.21.53](https://github.com/flanksource/clicky/compare/v1.21.52...v1.21.53) (2026-07-31)


### ⚠ BREAKING CHANGES

* **api:** Change AddTiming to accept TimingMetric instead of separate name and duration arguments

* build(examples): Update Clicky dependency to v1.21.52

### ✨ Features

* **api:** support timing counters ([#172](https://github.com/flanksource/clicky/issues/172)) ([1d67dc6](https://github.com/flanksource/clicky/commit/1d67dc64632981aa1ae7f9b02eb76b427c93ff8c))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.52 [skip ci] ([43a37b8](https://github.com/flanksource/clicky/commit/43a37b8cf2bd44542282a398e20f9b872a60ecd2))

## [1.21.52](https://github.com/flanksource/clicky/compare/v1.21.51...v1.21.52) (2026-07-30)


### ✨ Features

* **api:** Support contextual entity actions and structured error responses ([6fb040f](https://github.com/flanksource/clicky/commit/6fb040f47dc21ee6fcd0f639653e9e02dc5ba52c))


### 🔧 Maintenance

* **deps:** Update entity example to clicky v1.21.51 ([9aede06](https://github.com/flanksource/clicky/commit/9aede0680f2013a3f32301ea85861450899b3938))
* **deps:** update Go module dependencies ([f78abda](https://github.com/flanksource/clicky/commit/f78abda2aa15c63421a5eb8005a57d846d7c00a0))
* **release:** pin sub-modules to v1.21.51 [skip ci] ([b4553fe](https://github.com/flanksource/clicky/commit/b4553fe28e2548fc39d0ea71de3391bae2d884f8))

## [1.21.51](https://github.com/flanksource/clicky/compare/v1.21.50...v1.21.51) (2026-07-27)


### 📦 Build System

* **deps:** bump the go_modules group across 2 directories with 1 update ([34a8e24](https://github.com/flanksource/clicky/commit/34a8e24bca5ef8df095a06530157ade4bebe71cd))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.50 [skip ci] ([6773025](https://github.com/flanksource/clicky/commit/6773025894d96ced2d85f0780476940a0a05f46a))

## [1.21.50](https://github.com/flanksource/clicky/compare/v1.21.49...v1.21.50) (2026-07-27)


### 🔧 Maintenance

* **deps:** update flanksource go dependencies ([8bc3adc](https://github.com/flanksource/clicky/commit/8bc3adc91b3801d30d2634773372cb327e911f35))
* **release:** pin sub-modules to v1.21.49 [skip ci] ([394ddf5](https://github.com/flanksource/clicky/commit/394ddf5a24501d8c1ed4a6c261dd8fb4b30e3326))

## [1.21.49](https://github.com/flanksource/clicky/compare/v1.21.48...v1.21.49) (2026-07-27)


### 🔧 Maintenance

* **deps:** update flanksource go dependencies ([21bff82](https://github.com/flanksource/clicky/commit/21bff82367ec5024c9b6a576a67655b143aa6338))
* **release:** pin sub-modules to v1.21.48 [skip ci] ([f8a518b](https://github.com/flanksource/clicky/commit/f8a518bd37ba723e8256e5df027ed094ad481579))

## [1.21.48](https://github.com/flanksource/clicky/compare/v1.21.47...v1.21.48) (2026-07-27)


### ⚠ BREAKING CHANGES

* **examples:** Chat no longer forces manual tool approval; execution now follows Captain chat service behavior.
* **aichat:** Remove the aichat server, Genkit, agent, attachment, thread, approval, streaming, and MCP APIs.

### ♻️ Code Refactoring

* **aichat:** Delegate Cobra tool adaptation to Captain ([8c44f09](https://github.com/flanksource/clicky/commit/8c44f094dcf3e3118b68987341678558b854daba))


### ⚡ Performance Improvements

* **rpc:** Cache OpenAPI documents with ETag revalidation ([3cc7d7f](https://github.com/flanksource/clicky/commit/3cc7d7fa5b35ebbea4356d566c96ef90bb5772ca))


### ✨ Features

* **aichat:** add attachment resolution for multimodal chat inputs ([0e6edf4](https://github.com/flanksource/clicky/commit/0e6edf4ea5c04aa3bddce937e5ff19a3e355d404))
* **examples:** Add Captain-backed entity demo serving and tests ([90fe144](https://github.com/flanksource/clicky/commit/90fe144e3e7545703059f95f614ddfa12fb6ef4e))
* **rpc:** expose top-level serve command and track RPC timing ([cb94c78](https://github.com/flanksource/clicky/commit/cb94c78898c120fecb673cfb33059d933e0e8186))
* **task:** Expose supervised process generations through task APIs ([eb3bb98](https://github.com/flanksource/clicky/commit/eb3bb981292ab486f07bde86fc852c8685e4abb7))


### 🐛 Bug Fixes

* **api:** Stabilize Markdown and terminal table rendering ([fbcaade](https://github.com/flanksource/clicky/commit/fbcaade4d64fd95e95cd2184547748796de6e6cb))
* **formatters:** preserve no-color settings in Markdown rendering ([9f8bfe1](https://github.com/flanksource/clicky/commit/9f8bfe1f6d47b0dc876dd729e48fb575de613046))
* **task:** Preserve dependency semantics and order terminal task output ([2840c30](https://github.com/flanksource/clicky/commit/2840c30d49b803415236194ac06ab6a9992052b1))


### 📦 Build System

* **deps:** align Captain and Clicky release candidates ([0115ea5](https://github.com/flanksource/clicky/commit/0115ea54c16985b25e72615b7a706f214624874a))
* **deps:** Update Go module dependencies ([4791a27](https://github.com/flanksource/clicky/commit/4791a27082e6e0ed2609685612ea55839b7f3fee))


### 🔧 Maintenance

* update generated and lock files ([dede45b](https://github.com/flanksource/clicky/commit/dede45bc7db491a6edc708b996b22246a587244b))
* **release:** pin sub-modules to v1.21.47 [skip ci] ([dd5a604](https://github.com/flanksource/clicky/commit/dd5a6041af0204dea87c6fba6277262817fb6a51))

## [1.21.47](https://github.com/flanksource/clicky/compare/v1.21.46...v1.21.47) (2026-07-26)


### 🔧 Maintenance

* **deps:** update dependency @flanksource/clicky-ui to v0.3.15 ([b82b735](https://github.com/flanksource/clicky/commit/b82b73533124e6a3dd9a1e1acb5ccd163b4f6a3a))
* **release:** pin sub-modules to v1.21.46 [skip ci] ([268eb74](https://github.com/flanksource/clicky/commit/268eb7428617f88e74f78583ab7dccac7624f4f3))

## [1.21.46](https://github.com/flanksource/clicky/compare/v1.21.45...v1.21.46) (2026-07-26)


### 🔧 Maintenance

* **deps:** update flanksource go dependencies ([7dfd69d](https://github.com/flanksource/clicky/commit/7dfd69d91b24adbcc0080a198dc077cc9972eaa9))
* **release:** pin sub-modules to v1.21.45 [skip ci] ([dc4ab68](https://github.com/flanksource/clicky/commit/dc4ab688c67321362960ad8919b66aa178699e3e))

## [1.21.45](https://github.com/flanksource/clicky/compare/v1.21.44...v1.21.45) (2026-07-23)


### ✨ Features

* **mcp:** Cobra commands for MCP server ([#149](https://github.com/flanksource/clicky/issues/149)) ([785d4ab](https://github.com/flanksource/clicky/commit/785d4ab8ae4fb8b3dd5cd3975610b50b79647d74))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.44 [skip ci] ([b2caeee](https://github.com/flanksource/clicky/commit/b2caeee45dddc9303c21e6217a2556bbea834d21))

## [1.21.44](https://github.com/flanksource/clicky/compare/v1.21.43...v1.21.44) (2026-07-23)


### 🔧 Maintenance

* **deps:** update flanksource go dependencies ([9c5e524](https://github.com/flanksource/clicky/commit/9c5e524be0a2c6b35d7c9ad5b510b999ece21e7c))
* **release:** pin sub-modules to v1.21.43 [skip ci] ([e04e741](https://github.com/flanksource/clicky/commit/e04e7416bb6c81d3674635e9bc1e32c71fc4e7c8))

## [1.21.43](https://github.com/flanksource/clicky/compare/v1.21.42...v1.21.43) (2026-07-22)


### 🔧 Maintenance

* **deps:** update flanksource go dependencies ([ed8e864](https://github.com/flanksource/clicky/commit/ed8e86444638662a560653044f1735b5475f83d2))
* **release:** pin sub-modules to v1.21.42 [skip ci] ([c159a32](https://github.com/flanksource/clicky/commit/c159a32375eeb6f16364ecd4e09c98584ce0b896))

## [1.21.42](https://github.com/flanksource/clicky/compare/v1.21.41...v1.21.42) (2026-07-22)


### 🐛 Bug Fixes

* genkit upgrade ([6723926](https://github.com/flanksource/clicky/commit/672392632d99cee20810936cb7ce4195e9573748))


### 🔧 Maintenance

* **deps:** update flanksource go dependencies ([2da5fd4](https://github.com/flanksource/clicky/commit/2da5fd439f3e83b56bf13228e84fa86742b3b0e6))
* **release:** pin sub-modules to v1.21.41 [skip ci] ([f597a7c](https://github.com/flanksource/clicky/commit/f597a7c831ccee74d719d6d70c846da91777f5bb))

## [1.21.41](https://github.com/flanksource/clicky/compare/v1.21.40...v1.21.41) (2026-07-22)


### 🔧 Maintenance

* go mod tidy on examples/entity ([8429206](https://github.com/flanksource/clicky/commit/8429206a24305b3cef0c4c23c845fcbb12cc7c91))
* **release:** pin sub-modules to v1.21.40 [skip ci] ([e98d7ab](https://github.com/flanksource/clicky/commit/e98d7abe88c0807f3c22f6d482dfe1113e2c86da))

## [1.21.40](https://github.com/flanksource/clicky/compare/v1.21.39...v1.21.40) (2026-07-17)


### 🐛 Bug Fixes

* **ci:** add least-privilege permissions to the openapi workflow job ([#148](https://github.com/flanksource/clicky/issues/148)) ([a683b5d](https://github.com/flanksource/clicky/commit/a683b5d24ce54b7c34745775185923da5cdd6d83))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.39 [skip ci] ([51970a4](https://github.com/flanksource/clicky/commit/51970a4d0f8df9c0c46746b1631c12f1c1897906))

## [1.21.39](https://github.com/flanksource/clicky/compare/v1.21.38...v1.21.39) (2026-07-16)


### 🐛 Bug Fixes

* **deps:** update Excelize to v2.11.0 ([bf03705](https://github.com/flanksource/clicky/commit/bf03705826e0fb303a61e86b27298e9297b9f20f))


### 🔧 Maintenance

* **deps:** tidy Go modules ([9021341](https://github.com/flanksource/clicky/commit/902134169a4db3878ddb81d619339b67a7b18c31))
* **release:** pin sub-modules to v1.21.38 [skip ci] ([456c327](https://github.com/flanksource/clicky/commit/456c327da9a3d0ad9eddb24e5199ae17eb157f32))

## [1.21.38](https://github.com/flanksource/clicky/compare/v1.21.37...v1.21.38) (2026-07-16)


### ⚠ BREAKING CHANGES

* **api:** Paged clicky-json responses no longer wrap rows in the data/page envelope.

### ♻️ Code Refactoring

* **aichat:** centralize model and tool metadata ([333eb42](https://github.com/flanksource/clicky/commit/333eb429f979114e0d03dd65cae1ff3552e2ea1a))


### ✨ Features

* add oxlint custom rules linting for clicky-ui webapp ([b4ffa0f](https://github.com/flanksource/clicky/commit/b4ffa0fc130cf23c16ef12773c7454d01d7aab6a))
* add support for hidden flags in CLI and schema generation ([d0923c6](https://github.com/flanksource/clicky/commit/d0923c6fe2bd93320aa16d047383829ad9ff44ea))
* preserve schema field order in markdown formatter output ([a2df8bd](https://github.com/flanksource/clicky/commit/a2df8bd7c70f00208e9c5ac5cc080834f92ff387))
* update model catalog to latest provider tiers ([d91b616](https://github.com/flanksource/clicky/commit/d91b61640a1db04322b676013c624d41cb039b8f))
* **aichat:** Add default permission and tool metadata support with canonical mode names ([fc0f74b](https://github.com/flanksource/clicky/commit/fc0f74bca5830b0ed5536b472924b913fbc82022))
* **api:** Add streaming table exports and export metadata ([2a89421](https://github.com/flanksource/clicky/commit/2a894217f6a31ed614a77b31a83d3a38c75c6342))
* **api:** support semantic columns and structured table values ([42cff19](https://github.com/flanksource/clicky/commit/42cff198fb43e6eb8f19bc56462c154e3bb7aab0))
* **entity:** add MCPToolHints for tool metadata and annotations ([12df84f](https://github.com/flanksource/clicky/commit/12df84fec4dfca851b518c47bd85b66908ca7a47))
* **mcp:** add MCP tool annotations and clicky meta support ([6645797](https://github.com/flanksource/clicky/commit/6645797749eaf471b1b4c6a9afa053c28d894cba))
* **rpc:** expose swagger command executor ([0ffa6cf](https://github.com/flanksource/clicky/commit/0ffa6cf87d36cf900460385a3f748d6e414022cc))


### 🐛 Bug Fixes

* Replace fmt.Printf with clicky logger and fix timing middleware edge case ([06f4cf6](https://github.com/flanksource/clicky/commit/06f4cf69ab8a10489709de8d8bb2e15b9f9a680a))
* **rpc:** Fix route deduplication for wildcard parameter name differences ([6f21fad](https://github.com/flanksource/clicky/commit/6f21fad37fdccc68ed32fe09f34faba92aaf1e48))
* **task:** fix data races and render lifecycle for task output ([d6b1715](https://github.com/flanksource/clicky/commit/d6b1715ff999c1be4ff0fd3df4309b05192f00ef))
* **task:** release runFunc when a task reaches a terminal state ([7b82d96](https://github.com/flanksource/clicky/commit/7b82d9692251cd4a228290b46330975dbf486ea2))


### 📚 Documentation

* **docs:** delegate agent workflow guidance to shared instructions ([a598fbe](https://github.com/flanksource/clicky/commit/a598fbe773bf4fa79b74386766f2e3ee6622d602))
* **skills:** add clicky development guides ([f8e7087](https://github.com/flanksource/clicky/commit/f8e708782b911a00ee2c1bf75627028e8afae344))


### 📦 Build System

* **aichat:** pin captain to f441c766 for unreleased agent API ([a8c61ab](https://github.com/flanksource/clicky/commit/a8c61aba3885af0a43a4ef8100e39c76d131a442))


### 🔧 Maintenance

* add UI and linting dependencies to webapp ([8ce55f7](https://github.com/flanksource/clicky/commit/8ce55f7db4f772497655e1066e181fca9c75adf6))
* update Go module dependencies to latest versions ([e910a25](https://github.com/flanksource/clicky/commit/e910a257277d1b2d1de06704b67070076dcdfe56))
* **release:** pin sub-modules to v1.21.37 [skip ci] ([d5f340c](https://github.com/flanksource/clicky/commit/d5f340cc1ae28666c6d84ffe1c3d06285a9d3cfd))

## [1.21.37](https://github.com/flanksource/clicky/compare/v1.21.36...v1.21.37) (2026-07-13)


### 📦 Build System

* **deps:** bump the go_modules group across 4 directories with 1 update ([780f381](https://github.com/flanksource/clicky/commit/780f38115f19c394a690b52b083ddd208d299584))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.36 [skip ci] ([0101296](https://github.com/flanksource/clicky/commit/010129678415757536e4d91ca609e0dabae1ae64))

## [1.21.36](https://github.com/flanksource/clicky/compare/v1.21.35...v1.21.36) (2026-07-05)


### ✅ Tests

* skip PDF formatter integration test ([3f66763](https://github.com/flanksource/clicky/commit/3f66763b0a4081c4f26108163d8d3e083765a8b7))


### 🐛 Bug Fixes

* **deps:** patch security vulnerabilities ([9535cca](https://github.com/flanksource/clicky/commit/9535cca8d1595522a739ca5c383c45171ccd54ad))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.35 [skip ci] ([9bd97b7](https://github.com/flanksource/clicky/commit/9bd97b705513fc94675e073714bb352f9b5a3105))

## [1.21.35](https://github.com/flanksource/clicky/compare/v1.21.34...v1.21.35) (2026-07-02)


### 🔧 Maintenance

* remove dependabot configuration ([622e2e9](https://github.com/flanksource/clicky/commit/622e2e9fcad4f2878cba5e4a86c2b69db67f16c6))
* **release:** pin sub-modules to v1.21.34 [skip ci] ([aa49584](https://github.com/flanksource/clicky/commit/aa49584288d2ffcbea3bc82225e58147e1aaa164))

## [1.21.34](https://github.com/flanksource/clicky/compare/v1.21.33...v1.21.34) (2026-06-30)


### ♻️ Code Refactoring

* Refactor cache and store layer with abstract cache.Store interface ([b766cd3](https://github.com/flanksource/clicky/commit/b766cd3cdbc4baeb42147430dda0e4f01c29e718))
* **aichat:** depend on captain pkg/api runtime contract over pkg/ai ([21ce9d1](https://github.com/flanksource/clicky/commit/21ce9d17ccae4e7d6f1b7103259a9423f1570dba))


### ✨ Features

* **agent:** add captain agent-framework engine for claude-agent and codex models ([10d1a6e](https://github.com/flanksource/clicky/commit/10d1a6ec7983f1cb12788c805e89eefa13b2514d))


### 🐛 Bug Fixes

* Fix and improve markdown parsing and entity metadata handling ([fd070b0](https://github.com/flanksource/clicky/commit/fd070b0f7e4145290413f9f8de6716e01834184b))


### 📦 Build System

* **aichat:** require captain v0.0.9 for the pkg/api runtime contract ([25a484b](https://github.com/flanksource/clicky/commit/25a484b6dc0fae329b87ec5d8b82e74b37136a98))
* **examples:** bump indirect captain to v0.0.9 ([05d1a4e](https://github.com/flanksource/clicky/commit/05d1a4ed0bdb4d6932217057f3a4e9ba2c105f39))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.33 [skip ci] ([250ebf9](https://github.com/flanksource/clicky/commit/250ebf9885a27c2a29a05d89ef73a897725e9650))

## [1.21.33](https://github.com/flanksource/clicky/compare/v1.21.32...v1.21.33) (2026-06-28)


### ⚠ BREAKING CHANGES

* **prompt:** PromptSelect, PromptMultiSelect, and PromptText now delegate to context-aware internal functions; behavior is unchanged for callers without a Scope.

### ✨ Features

* **exec:** add bidirectional stdio pipes for long-lived processes ([e93b8ca](https://github.com/flanksource/clicky/commit/e93b8ca2b80436d13a3d1915355331d7a5d7d0cc))
* **prompt:** add context-aware prompt routing and interactive sink support ([07e5ab6](https://github.com/flanksource/clicky/commit/07e5ab6c72a34ed6d6a56fa697b0aeaa9141f2cf))


### 🐛 Bug Fixes

* **ci,prompt,exec:** tidy go.mod and address review findings ([c1a9660](https://github.com/flanksource/clicky/commit/c1a9660240bcfe4f0f529b5c8524a17b142255a5))
* **ci:** tidy example submodule go.mod files ([fa5980c](https://github.com/flanksource/clicky/commit/fa5980c241bab6c63656adffab73063c56a9195a))


### 🔧 Maintenance

* **release:** pin sub-modules to v1.21.32 [skip ci] ([216e838](https://github.com/flanksource/clicky/commit/216e838fac14cf7f520f2e30e6c34f91dfda6a92))

## [1.21.32](https://github.com/flanksource/clicky/compare/v1.21.31...v1.21.32) (2026-06-26)


### 👷 CI/CD

* **release:** check out branch tip for GoReleaser and decouple submodule tags ([7cb946d](https://github.com/flanksource/clicky/commit/7cb946d709cca6e196819a9119fbf5219fa63150))

## [1.21.31](https://github.com/flanksource/clicky/compare/v1.21.30...v1.21.31) (2026-06-26)


### 👷 CI/CD

* **release:** rename goreleaser folder field to directory ([29bb8d6](https://github.com/flanksource/clicky/commit/29bb8d6575c8757250d4cc717425a56c4a2cc866))

## [1.21.30](https://github.com/flanksource/clicky/compare/v1.21.29...v1.21.30) (2026-06-26)


### 🐛 Bug Fixes

* **aichat:** pin clicky require to v1.21.29 so go get works ([95378c7](https://github.com/flanksource/clicky/commit/95378c720a13cf252c84a90f659b4248e51f599b))

## [1.21.29](https://github.com/flanksource/clicky/compare/v1.21.28...v1.21.29) (2026-06-26)


### ⚠ BREAKING CHANGES

* **cli:** Removed SourceMarkdown field from markdown Node and Document structures; removed PreserveSource option from markdown parser. Parser provenance fields are no longer included in clicky-json output.
* **lint:** Violation struct now includes Severity field; Result.Success now depends on HasErrors() rather than HasIssues().
* **rpc:** RPCOperation.Command is now entity.ExecutableCommand instead of *cobra.Command. Callers must wrap cobra commands with NewCobraExecutableCommand or use the new interface methods (Path, Name, RootName, Runnable, Hidden, IsBoolFlag, Execute).
* **entity:** Internal package reorganization; public API preserved via root clicky re-exports.
* **aichat:** ApprovalPolicy signature unchanged but ToolApprovalPolicy takes precedence; initGenkit now accepts optional ProviderCredential args; ThreadStore.Delete method added to interface; ClickyToolset.DefineTools now wraps DefineRegisteredTools which returns registeredTool structs.

### ♻️ Code Refactoring

* **entity,rpc,mcp,task:** extract entity model to subpackage and unify command execution ([074db76](https://github.com/flanksource/clicky/commit/074db7682fd3dadb6aabf800fc47939782691b33))
* **entity:** move entity package from root clicky to dedicated subpackage ([4a7a96b](https://github.com/flanksource/clicky/commit/4a7a96be0b1d8c54ff3dc3aaa9950ea06fd4e9d5))
* **entity:** reorganize entity-related files into dedicated package ([042e4f6](https://github.com/flanksource/clicky/commit/042e4f6f223a3466ca1da96a5f597337b258c134))
* **rpc:** extract cobra command execution to entity.ExecutableCommand adapter ([de23c99](https://github.com/flanksource/clicky/commit/de23c997673f2164b32528833f4d335e591bbe16))


### ✅ Tests

* **markdown:** add kitchen sink roundtrip and clicky JSON test ([0b9045a](https://github.com/flanksource/clicky/commit/0b9045af69ee2128c85f6482cfe8ddd3391037af))
* **prompt_test:** Fix race condition in PTY output capture by waiting for reader drain ([812891a](https://github.com/flanksource/clicky/commit/812891a9b35b0fe1897b9ed4d406adcef9f30949))


### ✨ Features

* **aichat:** Add tool grouping support for preferences UI ([da7cc53](https://github.com/flanksource/clicky/commit/da7cc5332fd39c9d19859b44df7bc511a5e96d47))
* **aichat:** Add tool preferences, runtime settings, and request-scoped provider credentials ([c800642](https://github.com/flanksource/clicky/commit/c800642ea1119420d2e295b661baf055b70a3ca2))
* **api:** add support for markdown block elements (heading, blockquote, footnotes) ([ebbb9ac](https://github.com/flanksource/clicky/commit/ebbb9ac4c139e815048ae8b3929e1a4fe5e9dc9d))
* **cli:** add schema-less input format support for markdown, json, yaml, and text ([89e6d71](https://github.com/flanksource/clicky/commit/89e6d71cb30a6723c461da5a8ea8a81fb88db997))
* **docs,entity,examples:** Add local docs server and improve entity authoring guidance ([9679a4a](https://github.com/flanksource/clicky/commit/9679a4ac0629f1e5c6dac7b4eee6e6b85fcfc44e))
* **entity:** add reusable named filters with typed and dynamic entity support ([7a830f3](https://github.com/flanksource/clicky/commit/7a830f312dae3b6178ab2b79c0e009cdc0ae4789))
* **examples:** add markdown editor page with preview API ([c8076ea](https://github.com/flanksource/clicky/commit/c8076ea4713495da4de18b6d57152f782251d83d))
* **examples/entity:** add Vite HMR dev server support for local clicky-ui development ([9912ca1](https://github.com/flanksource/clicky/commit/9912ca1658648a6bb4e0afa0995698089fcc63e7))
* **exec:** detect compiler activity during process startup ([dc6ebb8](https://github.com/flanksource/clicky/commit/dc6ebb8d3fef20fdb42632ec907d692c15c98b70))
* **lint:** add severity levels and entity registration checks ([6c5ce9b](https://github.com/flanksource/clicky/commit/6c5ce9b4839a587b49504719a37ebdaed8057c22))
* **markdown:** Add markdown parsing with structured document support ([656e8e4](https://github.com/flanksource/clicky/commit/656e8e456834e82c07fedbb933b516bd42d94fc6))


### 🐛 Bug Fixes

* **aichat,entity,markdown,rpc,cmd,lint:** address CodeRabbit findings on PR [#119](https://github.com/flanksource/clicky/issues/119) ([1742312](https://github.com/flanksource/clicky/commit/17423120ed39d6e1841797ee385e0d4cb1ca940b)), closes [#127](https://github.com/flanksource/clicky/issues/127) [#128](https://github.com/flanksource/clicky/issues/128)
* **rpc,aichat,lint,api,exec:** address PR [#119](https://github.com/flanksource/clicky/issues/119) CI failures and review comments ([e5e0aea](https://github.com/flanksource/clicky/commit/e5e0aeae5e6ce5ff5dadd4b34e0e22d210c6612b))


### 👷 CI/CD

* **release:** add sub-module release workflow ([e273b40](https://github.com/flanksource/clicky/commit/e273b404bca1ff7ca56ff0524c3751b80620ef56))


### 📚 Documentation

* **gitignore:** Remove *.md from gitignore and add documentation files ([71862e0](https://github.com/flanksource/clicky/commit/71862e0fd2ebc4b46c4ec20cbe4b9b266b9d9f1e))

## [1.21.28](https://github.com/flanksource/clicky/compare/v1.21.27...v1.21.28) (2026-06-23)


### 🐛 Bug Fixes

* **aichat:** preserve dynamic tool names across chat turns ([156744d](https://github.com/flanksource/clicky/commit/156744d7550f8d14091250e6f5cbaf887e404ea8))

## [1.21.27](https://github.com/flanksource/clicky/compare/v1.21.26...v1.21.27) (2026-06-23)


### ✨ Features

* **aichat:** add runtime model registry ([58410db](https://github.com/flanksource/clicky/commit/58410dbdaaf73a353005520d5f01fddad99d4275))

## [1.21.26](https://github.com/flanksource/clicky/compare/v1.21.25...v1.21.26) (2026-06-23)


### ✨ Features

* **formatters:** add Objects/ExecutionRoots payload fields to ClickyNode ([84f4845](https://github.com/flanksource/clicky/commit/84f4845e62c8991463aaca994d7842e6f3f907f9))

## [1.21.25](https://github.com/flanksource/clicky/compare/v1.21.24...v1.21.25) (2026-06-20)


### ✅ Tests

* **batch:** uncomment TestBatch_ErrorIdentification ([1baedde](https://github.com/flanksource/clicky/commit/1baedde5f671e88237257b99320d44691798f98e))
* **formatters:** cover map[string]any input for markdown paths ([2dd611a](https://github.com/flanksource/clicky/commit/2dd611a365d2c161038b9244829a23f7aa0ac79f)), closes [flanksource/clicky#38](https://github.com/flanksource/clicky/issues/38)


### 🐛 Bug Fixes

* **batch:** detect item timeout by elapsed time, not context state ([391e6f5](https://github.com/flanksource/clicky/commit/391e6f5958c21cbdec51f2b01b83d46bdc18d393))
* **formatters:** handle map input in ToPrettyData ([c21fd39](https://github.com/flanksource/clicky/commit/c21fd3991ad84233f1d49b42204b68de0573c615))

## [1.21.24](https://github.com/flanksource/clicky/compare/v1.21.23...v1.21.24) (2026-06-16)


### ✨ Features

* **aichat:** add newer Anthropic models ([56ed4f0](https://github.com/flanksource/clicky/commit/56ed4f064f7c2ef20eba08b21c503acf247981a4))


### 🐛 Bug Fixes

* **aichat:** set Anthropic max tokens ([d6f4892](https://github.com/flanksource/clicky/commit/d6f4892110c7eb9da0101ee5d43cb00ce08bf554))

## [1.21.23](https://github.com/flanksource/clicky/compare/v1.21.22...v1.21.23) (2026-06-15)


### ✨ Features

* **exec:** add process supervision with resource limits and port detection ([e8972b6](https://github.com/flanksource/clicky/commit/e8972b6f44b1e12b861cc8720eb2cd2f28573fc3)), closes [#123](https://github.com/flanksource/clicky/issues/123)
* **webapp:** Wire ChatWidget to operations client for tool parity ([b542518](https://github.com/flanksource/clicky/commit/b542518dd3684db6bf35f24f1c5482745398ba20))

## [1.21.22](https://github.com/flanksource/clicky/compare/v1.21.21...v1.21.22) (2026-06-15)


### 🐛 Bug Fixes

* Improve in-memory timeseries store write performance ([#110](https://github.com/flanksource/clicky/issues/110)) ([bf79215](https://github.com/flanksource/clicky/commit/bf79215890ea1059a38c6905b6f723a311bb84f9))

## [1.21.21](https://github.com/flanksource/clicky/compare/v1.21.20...v1.21.21) (2026-06-14)


### 🔧 Maintenance

* add Apache 2.0 license ([1ef624b](https://github.com/flanksource/clicky/commit/1ef624be7410db462cdb074730492d9d01825275))

## [1.21.20](https://github.com/flanksource/clicky/compare/v1.21.19...v1.21.20) (2026-06-14)


### ⚠ BREAKING CHANGES

* **api:** NewTableFrom now returns a table with headers for empty slices instead of an empty table. TryTypedValue now returns a TypedValue with a header-only table for empty TableProvider slices instead of nil.

### ✅ Tests

* **task:** add testdata YAML files for task testing ([990f51d](https://github.com/flanksource/clicky/commit/990f51d5ff2b53ff27d0b087588880dcc1da94e8))
* **task:** isolate batch tests from global task manager ([ba6a373](https://github.com/flanksource/clicky/commit/ba6a373da524b15e6dadceed895b9b2ba18474df))


### ✨ Features

* **aichat:** Add AI chat backend with tool approval and conversation persistence ([ebabb9b](https://github.com/flanksource/clicky/commit/ebabb9b08a3f044a82300a4858d7c406cd3dda1c))
* **aichat:** Add token usage tracking and cost calculation for chat turns ([3cf6bee](https://github.com/flanksource/clicky/commit/3cf6bee96b03e3191dccb5a9f73eec11d30c608c))
* **api:** emit table schema for empty TableProvider slices ([b3157fd](https://github.com/flanksource/clicky/commit/b3157fdfef6ecf388cde7704965a68f795636d00))

## [1.21.19](https://github.com/flanksource/clicky/compare/v1.21.18...v1.21.19) (2026-06-12)


### ✨ Features

* **sse:** add RunsSSEHandler for streaming run listings with deduplication ([f4bb6ca](https://github.com/flanksource/clicky/commit/f4bb6cabde8c5be14dd25041799d39e2d8ed2ab4))

## [1.21.18](https://github.com/flanksource/clicky/compare/v1.21.17...v1.21.18) (2026-06-11)


### ✨ Features

* **cache:** add generic cache-browser API with valkey impl ([#114](https://github.com/flanksource/clicky/issues/114)) ([8e20a9a](https://github.com/flanksource/clicky/commit/8e20a9add8b422d1e8147407a2f9c6acd5c5c7ef))

## [1.21.17](https://github.com/flanksource/clicky/compare/v1.21.16...v1.21.17) (2026-06-09)


### ⚠ BREAKING CHANGES

* **docs:** --output-dir now writes one markdown file per controller directly into the directory instead of scaffolding a provider-based docs site. The --provider and --base-path flags are removed. Generated files no longer include YAML frontmatter.

### ♻️ Code Refactoring

* **docs:** simplify docs generation to write flat markdown files instead of scaffolding provider-based sites ([ef73ee7](https://github.com/flanksource/clicky/commit/ef73ee773ee94df5c78afe36ea8968096f6e3b3e))


### ✨ Features

* **docs:** add docs generation command with CLI reference and UI catalog ([cabe31f](https://github.com/flanksource/clicky/commit/cabe31fe46b8189afabd2df3d4268f2abba49b52))
* **task:** pluggable LiveRenderer for custom live/final rendering ([3be5046](https://github.com/flanksource/clicky/commit/3be50462948cc281f0737a41aa214b237d0cd92d))


### 🐛 Bug Fixes

* **api:** prevent blank lines in tree labels and large description lists from causing excessive padding ([24e9666](https://github.com/flanksource/clicky/commit/24e966668f776304b2344ee45328ae3813615a99))

## [1.21.16](https://github.com/flanksource/clicky/compare/v1.21.15...v1.21.16) (2026-06-09)


### ✨ Features

* **api,rpc:** Add CollapseANSI flag and multi-operand action path handling ([633d28b](https://github.com/flanksource/clicky/commit/633d28b2ae8ed112aa27bb44d308810eb69371b9))

## [1.21.15](https://github.com/flanksource/clicky/compare/v1.21.14...v1.21.15) (2026-06-07)


### ⚠ BREAKING CHANGES

* **entity:** runEntityOp now extracts paged results via PageRows() interface method before formatting, changing how paged responses are serialized in RPC responses.

### ✨ Features

* **entity:** add pagination support for entity list operations ([6903915](https://github.com/flanksource/clicky/commit/69039150788c3891ff7e9b8a82091830fbdf7e87))
* **rpc,entity:** add context-aware filter lookup support for request-scoped state ([442a560](https://github.com/flanksource/clicky/commit/442a56059fbadd47165a1ab0b3c69535017a031d))


### 🐛 Bug Fixes

* **entity,rpc:** address PR review comments and lint e2e go.sum failures ([28bd967](https://github.com/flanksource/clicky/commit/28bd96731b1703bc922a50bc2bb91f71fc2ee547))


### 📦 Build System

* **makefile:** add go mod tidy to fmt target for all modules ([eb82367](https://github.com/flanksource/clicky/commit/eb823671fd7b6d2863db35acf7ec8e0fed3c38cb))

## [1.21.14](https://github.com/flanksource/clicky/compare/v1.21.13...v1.21.14) (2026-06-03)


### ⚠ BREAKING CHANGES

* **entity,command,rpc:** None - all changes are additive with backward compatibility maintained through fallback to non-context variants.
* **task:** RunFilter.matches() renamed to RunFilter.Matches(); runMetaFromSnapshot() renamed to RunMetaFromSnapshot()
* **api,openapi,lint:** annotateEntityOperationCommand now requires an additional optionalID boolean parameter.

### ♻️ Code Refactoring

* **timeseries:** replace oipa references with generic app prefix ([d0cb68e](https://github.com/flanksource/clicky/commit/d0cb68e7b32f9229683caa2d5ba04e24bb867e3d))


### ✨ Features

* **api,openapi,lint:** Add optional ID support for entity actions and expand formatting helpers ([706ab62](https://github.com/flanksource/clicky/commit/706ab6203ec9b003e361084457b75d814d59297f))
* **entity,command,rpc:** add context-aware data functions for request-scoped state ([394a69c](https://github.com/flanksource/clicky/commit/394a69c15f8af3a076a1ca41de8312c8e2f8925b))
* **lint:** add render builder validation and helper-backed type detection ([dd00e26](https://github.com/flanksource/clicky/commit/dd00e26f9b175d6fff211a319dde1fe8dffc9940))
* **metrics:** add timeseries metrics store with in-memory and valkey backends ([786c3a5](https://github.com/flanksource/clicky/commit/786c3a5d8756f7f60378d0cffe28168241c2c9dc))
* **task:** Add OnBeforeGC hook and RunsRaw for GC lifecycle control ([4505a9f](https://github.com/flanksource/clicky/commit/4505a9f9cf1010acbbbe721f359348a2c42829ce))
* **task:** Add task registry with run listing, filtering, and drill-down APIs ([3045cfc](https://github.com/flanksource/clicky/commit/3045cfc7ba916da38e41701b099b3e4f15c7580d))


### 🐛 Bug Fixes

* **examples:** tag standalone demos with //go:build ignore ([11bbd07](https://github.com/flanksource/clicky/commit/11bbd075df9a163cb81628032a8b1ddaf71bddd8))
* **rpc:** serve ExecutionResponse envelope for structured wire formats ([f01a56a](https://github.com/flanksource/clicky/commit/f01a56a0d67c81fb486ce4ba8b43812602df244e))
* **task:** WaitFor returns result after in-closure terminal SetStatus ([d058287](https://github.com/flanksource/clicky/commit/d058287ac87ad0d2d652fd99055130439d7b3e80))


### 👷 CI/CD

* **workflows:** consolidate CI/CD workflows into gavel and dist ([6c9d5d5](https://github.com/flanksource/clicky/commit/6c9d5d5523a6583ba9eb4522e5db5bdc594f37a3))
* **workflows:** run gavel lint as raw step to avoid --show-passed injection ([a58f5c4](https://github.com/flanksource/clicky/commit/a58f5c4f3fc923fef40000454086904cc1edbdae))
* **workflows:** split gavel into separate test and lint jobs with node setup ([ce3c9c6](https://github.com/flanksource/clicky/commit/ce3c9c654148da4a5676fdfe6b9b05f3069094fb))


### 📚 Documentation

* **cache:** clarify SQLite driver selection rationale in comments ([8744c01](https://github.com/flanksource/clicky/commit/8744c0183331725fbca6bc81023ca6cd292f732e))


### 📦 Build System

* **cache:** Replace go-sqlite3 with modernc.org/sqlite for CGO-free builds ([7d4e343](https://github.com/flanksource/clicky/commit/7d4e3431678b3a17415d131c034de13c398f1f10))
* **webapp:** Add placeholder index.html for go:embed resolution in CI ([c4eee78](https://github.com/flanksource/clicky/commit/c4eee78d97d6e4fd566eacf83682494daddce08f))


### 🔧 Maintenance

* update docs ([df28a6c](https://github.com/flanksource/clicky/commit/df28a6c406da53e500222cd89c5ff505b98f3cb5))
* **examples:** tidy go.mod after tagging demos as build-ignore ([5e91e2f](https://github.com/flanksource/clicky/commit/5e91e2fe67617348ed5b45f9ac63fa2d84ce4f2b))

## [1.21.13](https://github.com/flanksource/clicky/compare/v1.21.12...v1.21.13) (2026-05-31)


### ♻️ Code Refactoring

* **exec:** Add thread-safe concurrent access to Process state ([235aac0](https://github.com/flanksource/clicky/commit/235aac06fd8a1ac134cf347411dd6deeb33228ed))


### 🔧 Maintenance

* **embed:** commit task-ui bundle + build it in release CI ([3d3b234](https://github.com/flanksource/clicky/commit/3d3b2342dbce51f9033fe1dc3fdebe59e68136e3))

## [1.21.12](https://github.com/flanksource/clicky/compare/v1.21.11...v1.21.12) (2026-05-31)


### ✨ Features

* **flags:** support comma-delimited shorthand in flag tags ([e498bb0](https://github.com/flanksource/clicky/commit/e498bb040a47fe314d52dcb9cc9d6da74cf1930f))


### 🔧 Maintenance

* bump gomplate and is-healthy for kubernetes v0.36.1 ([ac2b3d1](https://github.com/flanksource/clicky/commit/ac2b3d17cc8077cfda1a3aeda17b36d272f9f95e))

## [1.21.11](https://github.com/flanksource/clicky/compare/v1.21.10...v1.21.11) (2026-05-31)


### ✨ Features

* **api:** add Admonition and Keyed types for structured content rendering ([7a04589](https://github.com/flanksource/clicky/commit/7a0458939175a9597a129011e8daebb988b79307))
* **api:** Add PrettyShort interface for compact cell rendering and Link JSON payload support ([7702184](https://github.com/flanksource/clicky/commit/770218495b38eafa706ad31ac68c0962db836543))
* **entity,flags,rpc:** Add filter lifting, HTTP request population, and UI parameter roles ([0023d43](https://github.com/flanksource/clicky/commit/0023d438d1e625e5f280a1860fc763828be28120))
* **formatters:** Add ClickyDocument and ClickyText for direct Textable serialization ([db93e8d](https://github.com/flanksource/clicky/commit/db93e8d327b1bd59866e3f19ec6c2831103bb87f))


### 🐛 Bug Fixes

* **task:** enforce group concurrency at dequeue time instead of task body ([006f3b4](https://github.com/flanksource/clicky/commit/006f3b40034e8238c8dbd42128b470ec6791dcca))

## [1.21.10](https://github.com/flanksource/clicky/compare/v1.21.9...v1.21.10) (2026-05-27)


### ♻️ Code Refactoring

* **api,mcp,rpc:** extract helper functions and improve code organization ([1f17265](https://github.com/flanksource/clicky/commit/1f1726550675e064b311c96d2e45ef5d175d9162))


### ✨ Features

* **api,flags:** add unified diff rendering and grouped flag help output ([afc89b1](https://github.com/flanksource/clicky/commit/afc89b1de08c179be88ef529df5ac0cbfbc9c304))
* **api:** add stack trace parsing and rendering with source resolution ([074bef2](https://github.com/flanksource/clicky/commit/074bef245e1befcb58efeb80fdd440dc541269af))
* **entity:** add hidden _id column to wrapped entities ([e0ba5da](https://github.com/flanksource/clicky/commit/e0ba5daee66acb514fcef7f6516194eb9a618e7d))
* **entity:** add WithOptionalID for actions with flag-supplied targets ([85849dc](https://github.com/flanksource/clicky/commit/85849dc85f27ea5ce1f339127b91eab67edf8550))
* **examples:** Add syntax highlighting and stack trace rendering support ([0ef7feb](https://github.com/flanksource/clicky/commit/0ef7febd3496051526ef530e3de3ac2ee0fdd845))
* **mcp:** Add fluent Builder API and discover-tools MCP tool ([2f9a4da](https://github.com/flanksource/clicky/commit/2f9a4dae40bd66e0fae9a1ada1d10598d20dc7cc))
* **mcp:** add SSE transport, tools command, and multi-client install support ([693f311](https://github.com/flanksource/clicky/commit/693f311ebcb748cc860c1e9c17176391a6e5cb0d))
* **rpc,cobra:** Support rich error rendering and configurable converter paths ([98a40f9](https://github.com/flanksource/clicky/commit/98a40f944b18a07c837c590968df208e3cc9222a))


### 🐛 Bug Fixes

* **task:** treat StatusWarning as terminal state to freeze endTime ([8634866](https://github.com/flanksource/clicky/commit/86348660f8aebf4125d8d5991551a863f32cb950))


### 📚 Documentation

* **readme:** simplify and restructure README for clarity and brevity ([3ef7aba](https://github.com/flanksource/clicky/commit/3ef7aba737d9bbf6bf478c511dc99373042bfc8f))


### 📦 Build System

* **makefile:** add git commit and build date to binary via ldflags ([d9a3536](https://github.com/flanksource/clicky/commit/d9a3536359edfdf5e3e99e65e38cc38e8975afe0))


### 🔧 Maintenance

* **deps:** clean up unused dependencies in go.sum ([93dfe02](https://github.com/flanksource/clicky/commit/93dfe023c858cd3e78b29d00f2ce781d9cdaef28))
* **deps:** update dependencies to latest versions ([63987c5](https://github.com/flanksource/clicky/commit/63987c5b8b34375d791cb6da199585c551184827))
* **deps:** update dependencies to latest versions ([4999a86](https://github.com/flanksource/clicky/commit/4999a86655f35ef73e1aa79e0a5bcecd20669e9d))
* **deps:** update Go dependencies in examples module ([73dd9f9](https://github.com/flanksource/clicky/commit/73dd9f9bfb71f860c9401f6b9c7920767d8f6b5d))

## [1.21.9](https://github.com/flanksource/clicky/compare/v1.21.8...v1.21.9) (2026-05-12)


### ♻️ Code Refactoring

* **api,mcp,rpc:** extract helper functions and improve code organization ([f85ce24](https://github.com/flanksource/clicky/commit/f85ce248eb44808aaf0590856c96c1233ff83a03))
* **api:** simplify switch statement in parseJavaFrame ([fc8746a](https://github.com/flanksource/clicky/commit/fc8746a3dc8495f07d1d6025fb30f54aec7d34a0))


### ✨ Features

* **api,flags:** add unified diff rendering and grouped flag help output ([06e98ad](https://github.com/flanksource/clicky/commit/06e98adcbdfe4c4bced613d1bc3c92cc7d15d9b9))
* **api:** add stack trace parsing and rendering with source resolution ([a76d8ec](https://github.com/flanksource/clicky/commit/a76d8ecbecef68009b4d7ee34d93da6d0d1e119f))
* **api:** Add structured HTML rendering for stack traces with syntax highlighting ([3e6e880](https://github.com/flanksource/clicky/commit/3e6e880e9c3895332fbd5c8bb0c94eb158c161d1))
* **entity:** add hidden _id column to wrapped entities ([43aca2c](https://github.com/flanksource/clicky/commit/43aca2c10e03c08bab6db98ea84362f396b6b363))
* **examples:** Add syntax highlighting and stack trace rendering support ([cd1558a](https://github.com/flanksource/clicky/commit/cd1558abad79dd467471a1ef10cb900541fabe7e))
* **formatters:** add StackTrace rendering support to HTML formatters ([6beea3b](https://github.com/flanksource/clicky/commit/6beea3b4a1e20086316b40593595203a762391b1))
* **mcp:** Add fluent Builder API and discover-tools MCP tool ([9cb5cb9](https://github.com/flanksource/clicky/commit/9cb5cb964e37147e2d22bccff68c89c1e4997ad9))
* **mcp:** add SSE transport, tools command, and multi-client install support ([9345367](https://github.com/flanksource/clicky/commit/9345367ddf29b9d0bbf1eb60da3f9add27493df3))


### 📦 Build System

* **makefile:** add git commit and build date to binary via ldflags ([04f17df](https://github.com/flanksource/clicky/commit/04f17df0c43337c9d09ea29de792ed1a682788b4))


### 🔧 Maintenance

* **deps:** clean up unused dependencies in go.sum ([6b74c36](https://github.com/flanksource/clicky/commit/6b74c36624f1c7679fb03f40d9770840c47f9856))

## [1.21.8](https://github.com/flanksource/clicky/compare/v1.21.7...v1.21.8) (2026-05-01)


### ⚠ BREAKING CHANGES

* Entity type signature changed from Entity[T, ListOpts] to Entity[T, ListOpts, R]. Action and BulkAction are now factory functions returning interface types; update action definitions to use Action(), ActionWithFlags(), BulkAction(), BulkFilterAction(), or BulkActionWithFilter().

* chore(gitignore): ignore entity webapp dist directory

Add examples/enitity/webapp/dist/ to gitignore to prevent build artifacts from being tracked in version control.

* feat(entity): Add explicit HTTP method override for entity operations

Add optional Method field to EntityOperation and ActionInfo to allow explicit HTTP method specification for generated RPC/OpenAPI routes. This enables actions to override the default inferred HTTP method (e.g., using GET for a records action instead of the inferred POST).

The Method field is propagated through the command annotation system and checked during HTTP method inference in the RPC converter, allowing fine-grained control over operation semantics.

Includes test coverage for entity actions with explicit GET method using nested entity paths.

* feat(task): Add stderr gating to prevent corruption during interactive render

Introduce IsInteractiveRenderActive() to check if the task renderer owns the TTY, and GatedStderr() writer that silently drops writes when interactive rendering is active. This allows callers that emit to stderr (e.g., loggers, debug prints) to avoid corrupting the renderer's in-place frame without requiring explicit coordination.

The gating is stateless and rechecks ownership per write, enabling writers captured before rendering starts to still gate correctly when the renderer later acquires the TTY.

* feat(api): add stack trace parsing and rendering with source resolution

Introduce comprehensive stack trace support with language-agnostic parsing, styled rendering, and extensible source resolution. Adds StackTrace, StackFrame types and ParseJavaStackTrace parser to api package, with public convenience wrappers in clicky root. Includes support for frame filtering, context lines, and max frame truncation.

Also adds MultiFilter type for comma-separated flag values with include/exclude semantics, and fixes field value assignment to support type conversion in flags package.

Updates cache debug output to use task.GatedStderr() instead of os.Stderr to prevent log lines from breaking interactive renderer frame accounting. Fixes recursive struct handling in OpenAPI schema generation by tracking visited types.

Refs: stack trace rendering, source context, Java exception parsing

* docs(api): replace example package names with generic examples

Update documentation and test examples to use generic package names such as `com.example.admin`, making them suitable for public use.

### ✨ Features

* add entity response types, task stderr gating, and stack trace support ([#101](https://github.com/flanksource/clicky/issues/101)) ([0a2d157](https://github.com/flanksource/clicky/commit/0a2d157cba2928224e80588631d404b67b4e81ab))

## [1.21.7](https://github.com/flanksource/clicky/compare/v1.21.6...v1.21.7) (2026-04-30)


### ✨ Features

* support windows ([bffc0d9](https://github.com/flanksource/clicky/commit/bffc0d9d619ab2911ebd1c386b6ea93362ef0ce6))

## [1.21.6](https://github.com/flanksource/clicky/compare/v1.21.5...v1.21.6) (2026-04-27)


### ⚠ BREAKING CHANGES

* **formatters:** FormatWithOptions now delegates to FormatWithContext internally; custom FormatManager implementations should override FormatWithContext instead.
* **api,ui,example:** stackWindowOpts now uses From and To time.Time fields instead of UpdatedSince and Window duration fields. Content-Type header for clicky-json format changed from application/clicky+json to application/json+clicky.

Refs: entity demo tests, example app routing, API response handling
* **formatters:** The Content-Type header for clicky JSON responses is now application/json+clicky instead of application/clicky+json. Clients should update their expectations, though the legacy format is still accepted in Accept headers.

### ✨ Features

* **api,rpc,entity:** Add Link types and entity operation annotations for OpenAPI ([3bf7d81](https://github.com/flanksource/clicky/commit/3bf7d81eaa910c0a9f80fda5b42da79fdb2e08b8))
* **api,ui,example:** add time range filtering and entity detail page navigation ([0b78123](https://github.com/flanksource/clicky/commit/0b7812316e2917fd60872afb763315fee1babc97))
* **api:** add LabelBadge type for two-part pill badges ([8874efb](https://github.com/flanksource/clicky/commit/8874efba4b9b327e0c89b8633211ff376ad1a530))
* **entity-example:** add link and linkcommand examples page with deep-linking support ([d6d89b6](https://github.com/flanksource/clicky/commit/d6d89b6db93ff2ccf2e523e56de9405595932be3))
* **entity:** Add filter lookup support for dynamic filter metadata and completions ([168e9b2](https://github.com/flanksource/clicky/commit/168e9b2f6b679c7d58b366d322eb86ee16713ff5))
* **formatters:** add format callbacks and link/command support ([b19923a](https://github.com/flanksource/clicky/commit/b19923a7baf1af3c375b79293a0468956463cd76))
* **formatters:** standardize clicky JSON content type to application/json+clicky ([a899d50](https://github.com/flanksource/clicky/commit/a899d50a0a8d3e2b0637ffa600edaca1e7cd23f8))
* **prompt:** Add interactive prompt APIs with select, multi-select, and text input ([ad6a55d](https://github.com/flanksource/clicky/commit/ad6a55dcd247fbd44a3759bb9f45ba0ebc0b1f72))
* **task,examples:** Add interactive prompt support and task terminal ownership management ([5218f72](https://github.com/flanksource/clicky/commit/5218f72d2bae065ea4b9d9a106f22ba1f04def54))
* **task,lint,log:** add output capture and log serialization for clean task rendering ([6dc5e67](https://github.com/flanksource/clicky/commit/6dc5e67b80a661e04c5e4584c0d888bf75d78ee2))
* **task:** improve task rendering with priority-based ordering and collapsing ([aaa5043](https://github.com/flanksource/clicky/commit/aaa5043d1e1db625199f73a1eacbadd40dd86965))


### 🐛 Bug Fixes

* address PR [#99](https://github.com/flanksource/clicky/issues/99) test failures and CodeRabbit review ([db4f748](https://github.com/flanksource/clicky/commit/db4f748f776ad092d0d2e8bc9f0e74ac7d81dc70))


### 🔧 Maintenance

* **examples:** remove legacy example files and update dependencies ([190395f](https://github.com/flanksource/clicky/commit/190395f744be83e39cb53db0970f355a3eb3abd1))

## [1.21.5](https://github.com/flanksource/clicky/compare/v1.21.4...v1.21.5) (2026-04-21)


### ✨ Features

* **exec:** add atomic process tree termination with WithProcessGroup and KillTree ([0537211](https://github.com/flanksource/clicky/commit/05372118ae07217102601836cc27025e01d0e96b))
* **formatters,entity,rpc:** add clicky-json format and typed flags support for entities ([e541744](https://github.com/flanksource/clicky/commit/e54174494b77dcab166a25a13e94313029ba195d))


### 🐛 Bug Fixes

* **cobra_command:** track args field separately from flag lookup to support dual flag+args ([bdc4049](https://github.com/flanksource/clicky/commit/bdc40499ef85111de1ab923a28335b4056b6aeea))

## [1.21.4](https://github.com/flanksource/clicky/compare/v1.21.3...v1.21.4) (2026-04-14)


### 🐛 Bug Fixes

* **api,text:** Fix language normalization and style preservation in code blocks Improve code block rendering and text styling: ([#97](https://github.com/flanksource/clicky/issues/97)) ([4204ea9](https://github.com/flanksource/clicky/commit/4204ea90458d8376ecfdfc7c787a9d0352460e52))

## [1.21.3](https://github.com/flanksource/clicky/compare/v1.21.2...v1.21.3) (2026-04-13)


### 🐛 Bug Fixes

* **ci:** use semantic-release-action so step outputs are populated ([ed488d3](https://github.com/flanksource/clicky/commit/ed488d3b3202e83fbcc9660221932c46994a0be9))

## [1.21.2](https://github.com/flanksource/clicky/compare/v1.21.1...v1.21.2) (2026-04-13)


### ♻️ Code Refactoring

* **api:** simplify html rendering with fmt.fprintf and static html provider ([f89e0ef](https://github.com/flanksource/clicky/commit/f89e0efcec2dc6a32454555aaf0e749838dac91c))


### ✨ Features

* **api:** add admin entity subcommands and entity id wrapping ([1cb238c](https://github.com/flanksource/clicky/commit/1cb238c56380804b54a33c83570795a9a8a20c16))
* **api:** add entity parent nesting and command aliases support ([664876f](https://github.com/flanksource/clicky/commit/664876f36aa12c4b04862fef8c4b94de68c53100))
* **ci:** upgrade go to 1.26 and add task-ui frontend builds ([fb0818d](https://github.com/flanksource/clicky/commit/fb0818d92a94674b14f17c535f78ed8f265b0e7f))
* **flags:** add support for column selectors in CSV and Excel files ([94692d4](https://github.com/flanksource/clicky/commit/94692d406d98cf06009bd138f546b6b652c2cef9))
* **format:** support multiple output sinks with format=file syntax ([97b69e9](https://github.com/flanksource/clicky/commit/97b69e97adb7d17d89e7b5d5b0e23ffa244994ee))
* **formatters:** add html-react formatter with embedded react component ([75373a6](https://github.com/flanksource/clicky/commit/75373a6059b4f16a5b29ff12d7a327ca9f73f65f))
* **lint:** add clickylint static analyzer for api.Text usage patterns ([1fa3ab2](https://github.com/flanksource/clicky/commit/1fa3ab23766554170acd4b7ee684f55e3a307d0b))
* **mcp:** add install command and improve stdio handling ([c39ccce](https://github.com/flanksource/clicky/commit/c39cccee7cfb4e09e1fefef5b131e0e4ddb4b4a8))
* **ui:** add task progress web ui with sse streaming and json api ([29720c1](https://github.com/flanksource/clicky/commit/29720c101adb69865809939faeea9dcd62725c18))


### 🐛 Bug Fixes

* address PR [#94](https://github.com/flanksource/clicky/issues/94) review feedback and lint failures ([3865926](https://github.com/flanksource/clicky/commit/386592613d59dc791dc5e840452918b138eef41b))
* restore lint testdata stub dropped during rebase ([644b7df](https://github.com/flanksource/clicky/commit/644b7df03f36829efda907a6331eeccbd6e5f3d0))
* **api:** prevent panic when all table columns are filtered out ([5eea6b5](https://github.com/flanksource/clicky/commit/5eea6b5151f29752f8aa351517869cb02eeff74e))
* **ci:** add gitignore negations for task-ui and golangci config ([ed1a06f](https://github.com/flanksource/clicky/commit/ed1a06f6a89e488399e9e6c89c905e1b71e21e09))
* **ci:** trigger release directly on push to main ([704a544](https://github.com/flanksource/clicky/commit/704a5442de7e147a00597564c6a9f767bc7bad1e))
* **rpc:** improve command executor robustness and path sanitization ([e9b776a](https://github.com/flanksource/clicky/commit/e9b776a2c0d6405de9a5f23ca92195d6e0bf01e4))

## [1.21.1](https://github.com/flanksource/clicky/compare/v1.21.0...v1.21.1) (2026-03-26)


### ⚠ BREAKING CHANGES

* **api:** add custom actions and bulk actions to entities

### ✨ Features

* **api:** add custom actions and bulk actions to entities ([6f06836](https://github.com/flanksource/clicky/commit/6f068367c8909dd3d9e2033238ef406cf3798cc6))
* **rpc:** add structured data support to rpc operations via direct function invocation ([109c950](https://github.com/flanksource/clicky/commit/109c9504f51365eb66a821ae1c7b67d06a82baa9))


### 🔧 Maintenance

* bump version ([879e50c](https://github.com/flanksource/clicky/commit/879e50c896c6c4d9fc9d1ce4e145f017e7c49f0e))
* **build:** update release workflow and adjust versioning strategy ([c977f7e](https://github.com/flanksource/clicky/commit/c977f7e763460fa2ab8e6060b13f35cd1b1bbb5c))
* **release:** 2.1.0 [skip ci] ([eb59755](https://github.com/flanksource/clicky/commit/eb59755d7f9bf86635750f11be2448d8b3a582a0))

## [2.1.0](https://github.com/flanksource/clicky/compare/v2.0.0...v2.1.0) (2026-03-26)


### ✨ Features

* **rpc:** add structured data support to rpc operations via direct function invocation ([109c950](https://github.com/flanksource/clicky/commit/109c9504f51365eb66a821ae1c7b67d06a82baa9))

## [2.0.0](https://github.com/flanksource/clicky/compare/v1.20.0...v2.0.0) (2026-03-26)


### ⚠ BREAKING CHANGES

* **rpc:** extract route registration into separate method

### ♻️ Code Refactoring

* **rpc:** extract route registration into separate method ([5cf76c5](https://github.com/flanksource/clicky/commit/5cf76c5d09db34c31c6f6c96715b83c436b0424e))


### ✅ Tests

* **uber_demo:** add gavel fixture for --no-progress ANSI layout tests ([0f30bef](https://github.com/flanksource/clicky/commit/0f30befd4e7beedd8ac74c076a7f3544eb12b270))


### 🐛 Bug Fixes

* **tailwind:** fix text truncation to respect max width including ellipsis ([438bb96](https://github.com/flanksource/clicky/commit/438bb9626656d413b62cb468ff320358b6ee1aac))
* **task:** defer render loop start until first task is enqueued ([54b35fc](https://github.com/flanksource/clicky/commit/54b35fce7d45423e62d999bb7c412dce7a8d16e9))
* **task:** prevent deadlock when FailedWithError result is rendered ([7ad88b8](https://github.com/flanksource/clicky/commit/7ad88b8afe97e51b02f1168eb0bbe940e32180c7))

## [1.20.0](https://github.com/flanksource/clicky/compare/v1.19.0...v1.20.0) (2026-03-26)


### ✨ Features

* collapse completed tasks when they exceed terminal height ([4f9d07a](https://github.com/flanksource/clicky/commit/4f9d07a738e8917072cf9926fa360b21b5a8a67e))
* **tailwind:** add headtail truncation mode for showing first and last n lines ([7bde52f](https://github.com/flanksource/clicky/commit/7bde52fd68e1a125edc22d6ebeeb77f91456ee2e))
* **tailwind:** support terminal-relative dimensions in arbitrary classes ([cf65008](https://github.com/flanksource/clicky/commit/cf650089c2b1624c64636bfc073bee2296e61a41))


### 🐛 Bug Fixes

* html rendering of list of tables ([d0267d6](https://github.com/flanksource/clicky/commit/d0267d6ddc4b7dc59229f86eaa852ce6563f4b13))
* **api:** resolve no-color flag from environment variables ([027bdec](https://github.com/flanksource/clicky/commit/027bdecf3cbe7ada35c86adc9b93fb412cb0fcb2))


### 🔧 Maintenance

* go mod tidy ([1025b96](https://github.com/flanksource/clicky/commit/1025b96e5dccec72379224ef69a9ac8baa3b7199))
* reduce logging verbosity ([54badfc](https://github.com/flanksource/clicky/commit/54badfc237d96ab0e19eea3e8976529da0fa8cb6))
* use flankbot for semantic release ([93acf07](https://github.com/flanksource/clicky/commit/93acf074b276cc69c7e47b72522e2b0336c9d16d))

## [1.19.0](https://github.com/flanksource/clicky/compare/v1.18.1...v1.19.0) (2026-03-06)


### ✨ Features

* add support for collapsible row detail in table ([#85](https://github.com/flanksource/clicky/issues/85)) ([4b57695](https://github.com/flanksource/clicky/commit/4b5769553343b155c9f773432cce4c398cae47ab))

## [1.18.0](https://github.com/flanksource/clicky/compare/v1.17.0...v1.18.0) (2026-02-25)


### ♻️ Code Refactoring

* **task:** split manager.go and improve terminal safety ([a5d87ef](https://github.com/flanksource/clicky/commit/a5d87efeb0744072012a9de59b2a5ef8d9829f7e))


### ✨ Features

* **formatters:** add static HTML rendering for PDF output ([030d916](https://github.com/flanksource/clicky/commit/030d91654b772f1bf607ddfa679ecfdd7e12cf06))


### 🐛 Bug Fixes

* nil handling in pretty printers ([ec8f949](https://github.com/flanksource/clicky/commit/ec8f949ba6e3ab9924f1d19b5b25ccbf4b25c08e))


### 🔧 Maintenance

* go mod tidy ([c4206b6](https://github.com/flanksource/clicky/commit/c4206b6301546858d106a8e5c6122cbf6d2044df))

## [1.17.0](https://github.com/flanksource/clicky/compare/v1.16.2...v1.17.0) (2026-02-23)


### ♻️ Code Refactoring

* **task:** split manager.go and improve terminal safety ([ae606e9](https://github.com/flanksource/clicky/commit/ae606e9e821bd39c571ecf3fc8051d9e677235ee))


### ✨ Features

* **formatters:** add static HTML rendering for PDF output ([e070766](https://github.com/flanksource/clicky/commit/e0707664c325e90d12513a45393155b9aec4fce9))

## [1.16.2](https://github.com/flanksource/clicky/compare/v1.16.1...v1.16.2) (2026-01-27)


### 🐛 Bug Fixes

* prevent terminal corruption on shutdown/panic ([9d68d9a](https://github.com/flanksource/clicky/commit/9d68d9a64a978a49e7658bb3052e02b848f552c7))

## [1.16.1](https://github.com/flanksource/clicky/compare/v1.16.0...v1.16.1) (2026-01-27)


### 🔧 Maintenance

* code review fixes ([#75](https://github.com/flanksource/clicky/issues/75)) ([71a719d](https://github.com/flanksource/clicky/commit/71a719dd01f6510493628c697c80af1146d0bc2a))

## [1.16.0](https://github.com/flanksource/clicky/compare/v1.15.0...v1.16.0) (2026-01-27)


### ♻️ Code Refactoring

* improve CSV/HTML formatter handling of empty data ([934112a](https://github.com/flanksource/clicky/commit/934112aa65293dd51fccb374734de661050ead23))
* migrate task rendering to bubbletea ([1dc0bcf](https://github.com/flanksource/clicky/commit/1dc0bcf669df18d824859d0bc83b6a1833414344))
* rename TableProvider.Rows() to Row() for clarity ([5cdd030](https://github.com/flanksource/clicky/commit/5cdd030d98a3bcecae6524d786b1f52ad15aedbf))


### ✨ Features

* export Column builder in aliases ([026e98b](https://github.com/flanksource/clicky/commit/026e98b312127a30a7735fc159b1241874dd8890))


### 🐛 Bug Fixes

* use TryTypedValue for generic interface handling in struct fields ([a32c670](https://github.com/flanksource/clicky/commit/a32c6703164bf848b1f9afa78eda18a8acbb370a))


### 🔧 Maintenance

* fix tests ([0e9262e](https://github.com/flanksource/clicky/commit/0e9262e4bc82eafac69682666bc3b85937033ba1))
* remove pdf  dependencies ([fd87d74](https://github.com/flanksource/clicky/commit/fd87d74d38c4fcd9fe73c1450ac628fd473e2b3e))
* update dependencies ([73048ac](https://github.com/flanksource/clicky/commit/73048ac135d4f9e874079764b9b7f8218dae7a12))

## [1.15.0](https://github.com/flanksource/clicky/compare/v1.14.0...v1.15.0) (2026-01-27)


### ✅ Tests

* cover slack semibold markdown ([d12a994](https://github.com/flanksource/clicky/commit/d12a9943badb9f78cb1d454b3217bdad05307300))


### ✨ Features

* add slack-specific markdown rendering ([d8e38b8](https://github.com/flanksource/clicky/commit/d8e38b8ac461fc3555619059a8847813679bdd60))


### 🐛 Bug Fixes

* drop unused slack cell helper ([d7e665f](https://github.com/flanksource/clicky/commit/d7e665f1c8bd02016aa25a7a825387ebcc0af7f1))
* render slack collapsed sections without html ([c72a117](https://github.com/flanksource/clicky/commit/c72a117ac0a1fef3ef44779c49aad1108a1e57df))

## [1.14.0](https://github.com/flanksource/clicky/compare/v1.13.0...v1.14.0) (2026-01-21)


### ✨ Features

* HTML for email and fix html tables ([#66](https://github.com/flanksource/clicky/issues/66)) ([d2f670c](https://github.com/flanksource/clicky/commit/d2f670c46c2fa0580c842a11a9543e61d43878ce))

## [1.13.0](https://github.com/flanksource/clicky/compare/v1.12.2...v1.13.0) (2026-01-20)


### ✨ Features

* slack blocks formatter ([#59](https://github.com/flanksource/clicky/issues/59)) ([b4203d3](https://github.com/flanksource/clicky/commit/b4203d3762b0527a10958478dda533b1385d29e9))

## [1.12.2](https://github.com/flanksource/clicky/compare/v1.12.1...v1.12.2) (2026-01-19)


### ♻️ Code Refactoring

* simplify JSON/YAML formatters to use FormatValue directly ([92bc053](https://github.com/flanksource/clicky/commit/92bc0530ae1ce828c1a529c83bea79b4fcadacf8))
* simplify Tree/Table options from *bool to bool ([fce309e](https://github.com/flanksource/clicky/commit/fce309ee2815911d802c066ffc5faf2962e8cc84))


### ✅ Tests

* update formatter tests for date format and options changes ([d451b2e](https://github.com/flanksource/clicky/commit/d451b2ed3f4b055ece46fea8c34e489c5b07a5f9))


### 🐛 Bug Fixes

* deduplicate styles in Text.Styles() method ([665d616](https://github.com/flanksource/clicky/commit/665d616c4fe4fc7e271f73f7bbe40b5658e73b91))
* log command errors before returning ([0c2e57d](https://github.com/flanksource/clicky/commit/0c2e57da7c0e9ae920eaf24e5b2e1661b2f13d10))


### 🔧 Maintenance

* change exec run log level from debug to trace ([1df5f89](https://github.com/flanksource/clicky/commit/1df5f890bc5c83e5ce08c24cacae775e47af3485))
* misc formatting fixes ([47bb515](https://github.com/flanksource/clicky/commit/47bb515aa09057e96568f935dda61810e3a67906))

## [1.12.1](https://github.com/flanksource/clicky/compare/v1.12.0...v1.12.1) (2026-01-16)


### 🐛 Bug Fixes

* lint ([#60](https://github.com/flanksource/clicky/issues/60)) ([66cff66](https://github.com/flanksource/clicky/commit/66cff6648cb5ae36492eb38c688c1f8086f805af))

## [1.12.0](https://github.com/flanksource/clicky/compare/v1.11.2...v1.12.0) (2025-12-09)


### ♻️ Code Refactoring

* extract inline CSS/JS to go:embed files and use Iconify chevrons ([70fcd7f](https://github.com/flanksource/clicky/commit/70fcd7f1869641144b1ecfedb6e6346623df6887))
* remove Formatted(), Plain(), Markdown(), HTML() from FieldValue ([6b5b78c](https://github.com/flanksource/clicky/commit/6b5b78ce18fb43b4bb7651cd0359a3173809f0e5))
* **html:** use Value() + type switch instead of GetValue() ([61457b2](https://github.com/flanksource/clicky/commit/61457b2c8892412cc920d34149dff0b6baf6f680))
* **table:** make lipgloss table Textable-aware ([eb55aee](https://github.com/flanksource/clicky/commit/eb55aee4aca9018299fcae8cd9f1008f95c23014))


### ✨ Features

* batch timeouts ([f853be4](https://github.com/flanksource/clicky/commit/f853be4d73eabe83b1f1c402e36fb95f57f0c338))
* default to truncate-suffix when constraints specified ([df111ba](https://github.com/flanksource/clicky/commit/df111ba7d3245c776502e1f1e6e6eb5ca5b30636))
* implement nested table rendering in HTML with compact support ([99c8918](https://github.com/flanksource/clicky/commit/99c89182910dfb77e449e1a4a1c006d39dfbed61))
* migrate terminal tables to lipgloss (hybrid approach) ([26126c5](https://github.com/flanksource/clicky/commit/26126c57e852bed5664509c3a117acc831b915bd))
* migrate tree rendering to lipgloss ([ceadc44](https://github.com/flanksource/clicky/commit/ceadc44f4ce7fc1ff5c21e5baaa6877ea01e4765))
* proper rendering of api.Text and Textable in all formatters ([5f84f59](https://github.com/flanksource/clicky/commit/5f84f592407eecedb7fe47573f7aaed9e17960c8))
* refactor formatters to use FieldValue.Text and PrettyData.Pretty() ([0f7019d](https://github.com/flanksource/clicky/commit/0f7019d83be5937d9faa4de51cc1fa49cf7cb157))
* **ai:** add LLM agent adapter with structured output support ([9968fd2](https://github.com/flanksource/clicky/commit/9968fd27b4b23ffddd4034b52dfdd6b458dc837a))
* **formatters:** make TextTable self-contained with column schema ([40f0ee0](https://github.com/flanksource/clicky/commit/40f0ee0848c6371ea02022fe26b1228280b4f89c))


### 🐛 Bug Fixes

* add missing types and methods for compilation ([b331825](https://github.com/flanksource/clicky/commit/b331825e2964c76e86b68f3e1ed2001929973485))
* align tree chevrons to top ([c484df3](https://github.com/flanksource/clicky/commit/c484df31fa839a089963187a057a2911b605674c))
* args handling in clicky.AddCommand ([557b30a](https://github.com/flanksource/clicky/commit/557b30a79e36f43f331174614cc94dc41277cbbe))
* batch race conditions ([1bc0c88](https://github.com/flanksource/clicky/commit/1bc0c883b4c20f8312b5369669acbc50a000563c))
* check PrettyRow interface before extracting struct fields ([e5dca82](https://github.com/flanksource/clicky/commit/e5dca828bcb1b90952a50a6fa4043686dd18d4f1))
* duplicate rendering of logs with --no-progress ([26623d3](https://github.com/flanksource/clicky/commit/26623d3055d099e7a4649d0247a8bcd430637a44))
* formatting improvements ([99dd47d](https://github.com/flanksource/clicky/commit/99dd47d7503e46f3b0e1f1fa7057980e06bab14c))
* formatting tests ([0e6838e](https://github.com/flanksource/clicky/commit/0e6838e94c1a97ecf3db32cf934a3931390bd7f7))
* improve HTML tree rendering with embedded assets ([f049d29](https://github.com/flanksource/clicky/commit/f049d29dc9e9dc48522014ae234aaa31b7c5d39c))
* parse max-w unit suffixes (ch, px, rem, em) ([6870944](https://github.com/flanksource/clicky/commit/6870944dbae4a20cd14394f8b830e6810953a582))
* prevent truncate class from overwriting explicit max-w ([b671c3f](https://github.com/flanksource/clicky/commit/b671c3f3c1507eca557e928ba357376f864047ad))
* reset capture output when reusing exec wrappers ([77faf25](https://github.com/flanksource/clicky/commit/77faf25d7936f9adf57b2d01980a639cda741ea4))
* restore table rendering temporarily, fix ANSI test checks ([30fd9bc](https://github.com/flanksource/clicky/commit/30fd9bce79028a811fde4040f0382f336019970c))
* update test to handle Textable interface properly ([045a4fc](https://github.com/flanksource/clicky/commit/045a4fcdbc24b1f6b38ac0debad4f816544de09e))
* use interface assertion in NewTypedValue for nested trees ([d906ab6](https://github.com/flanksource/clicky/commit/d906ab686474dc9fa531314a644f43cd2bd1726a))
* wrap string values in Text for TextList compatibility ([a857c2f](https://github.com/flanksource/clicky/commit/a857c2ff32a836d127059ea61b07ff7748debba0))
* **html:** add fallback to data.Tree for tree fields ([999e3ca](https://github.com/flanksource/clicky/commit/999e3ca9f999aca4fbb0aa72f6ca035260053177))
* **task:** prevent hanging and terminal corruption in task manager ([c1f993b](https://github.com/flanksource/clicky/commit/c1f993b9a483aac3809c7d8f55521d64d8d928c4))
* **task:** resolve data races in Task and Manager ([ce82b46](https://github.com/flanksource/clicky/commit/ce82b4695b7bc8e447a6026fc21131b8c7f54785))
* **task:** resolve race conditions in batch.go ([107c875](https://github.com/flanksource/clicky/commit/107c875b488d0d2e8f8a80966cc21bcbf78ef495))


### 🔧 Maintenance

* ai refactorings ([049a4a9](https://github.com/flanksource/clicky/commit/049a4a918a7d6dd28a47ad8584e1543af7228544))
* fix lint errors ([f26f0f1](https://github.com/flanksource/clicky/commit/f26f0f186ed3a62b359960b413bcbdeb09f7e14b))
* fix nested html table output ([2e2a00d](https://github.com/flanksource/clicky/commit/2e2a00db977d216b3be32661f4fb81103234cae3))
* fix nested html tree output ([9045fd9](https://github.com/flanksource/clicky/commit/9045fd9e7a7888372cbb71c61c167c3fee722f44))
* fix test errors ([9f16c6c](https://github.com/flanksource/clicky/commit/9f16c6c47d7dd0271836d8ab616c294a8e0c5d29))
* fix tests ([b28a08b](https://github.com/flanksource/clicky/commit/b28a08bea64d4e91d967827930f8edd744b2d5d4))
* html fixes ([d02e990](https://github.com/flanksource/clicky/commit/d02e990cc8f126aaa27e2e7dab18cbd8af43791f))
* html table fixes ([199e562](https://github.com/flanksource/clicky/commit/199e5629a5cbad617cdffa168a26fefeafa95aa7))
* misc ([77da16b](https://github.com/flanksource/clicky/commit/77da16bed8ce41ec513c16e51811ad308f22e6c2))
* refactor formatters package ([cefe685](https://github.com/flanksource/clicky/commit/cefe685ef1d52b934b5e9d166b54c192f4ee80c7))
* refactor formatters package ([d65dfb3](https://github.com/flanksource/clicky/commit/d65dfb349384dcc6121136a614a5443766bf5fb8))
* review fixes ([7fbbaae](https://github.com/flanksource/clicky/commit/7fbbaaec22794de0c2cf12824b2408aea317c1c2))
* switch tree/table printing back to lipgloss ([52fc4c8](https://github.com/flanksource/clicky/commit/52fc4c8948be721851f7e55276f266a6f38a1fe6))
* uber demo ([7d921d9](https://github.com/flanksource/clicky/commit/7d921d9dc5ec3b77d11c46dc6e0b9b41ebd0697e))
* update examples ([b7fea73](https://github.com/flanksource/clicky/commit/b7fea735f8e683b790aaad7639752cd8bba0ce01))

## [1.11.2](https://github.com/flanksource/clicky/compare/v1.11.1...v1.11.2) (2025-11-21)


### 🐛 Bug Fixes

* bump golangci ([389eb1c](https://github.com/flanksource/clicky/commit/389eb1c6225d29be50e593a52817766c98086617))

## [1.11.1](https://github.com/flanksource/clicky/compare/v1.11.0...v1.11.1) (2025-11-11)


### 🔧 Maintenance

* formatting auto fix ([978f444](https://github.com/flanksource/clicky/commit/978f4440ef601ec17462b535af061d8ded2248d5))

## [1.11.0](https://github.com/flanksource/clicky/compare/v1.10.0...v1.11.0) (2025-11-03)


### ✨ Features

* **ai:** support new Claude API response format ([124659a](https://github.com/flanksource/clicky/commit/124659ac6e93b39324294cddb77307a5c65f3eb4))


### 🔧 Maintenance

* ai fixes ([ea0451c](https://github.com/flanksource/clicky/commit/ea0451c613534d7367bad953f3328d3c313b9cb6))
* misc formatting improvements ([eb8f3fc](https://github.com/flanksource/clicky/commit/eb8f3fc62f16bfc831990d48c0f8b2856ac94955))

## [1.10.0](https://github.com/flanksource/clicky/compare/v1.9.0...v1.10.0) (2025-10-30)


### ♻️ Code Refactoring

* move line processor to text package ([84dadc3](https://github.com/flanksource/clicky/commit/84dadc35a8bd2d9eaddc765fe3c487289ae56173))


### ✅ Tests

* refactor built-in processors to use table-driven tests ([7289f08](https://github.com/flanksource/clicky/commit/7289f08c34fcfa97c59741f066d258890ccfcfd6))


### ✨ Features

* add filtering ([ac773e2](https://github.com/flanksource/clicky/commit/ac773e21c926ec50ea3581e001d789acd89d3a08))
* add line processor middleware framework ([e9eb174](https://github.com/flanksource/clicky/commit/e9eb1740fb077ec740b3c2c00d3969f7eee8ca43))
* add RedactValues processor for known secrets ([d4c812e](https://github.com/flanksource/clicky/commit/d4c812ee933b923bf0dc4d2e8e09dde604e4f1eb))
* exec logging ([45a6bf6](https://github.com/flanksource/clicky/commit/45a6bf6c4ff20a3c5950610007970e72a376b9d4))
* implement tokenizer for RedactSecrets with ANSI support ([01d0869](https://github.com/flanksource/clicky/commit/01d086944c682273f390799e7b3dc66fbc4111d7))
* preserve keys when redacting secrets ([19c9019](https://github.com/flanksource/clicky/commit/19c90195e2c379508e0899597d2bc1c00bea38df))


### 🐛 Bug Fixes

* apply CEL filters to table data in FormatWithOptions ([c4311ce](https://github.com/flanksource/clicky/commit/c4311ceac3897620c9484458f7ad884716986e98))
* correct DescribeTable usage in builtin tests ([2ea0e08](https://github.com/flanksource/clicky/commit/2ea0e080434e68bdfc22bbf83424c33a7372d468))
* ensure consistent alphabetical ordering of map keys in pretty printing ([0df3297](https://github.com/flanksource/clicky/commit/0df329788f7f56466dfe4a2c62468f8900de3548))
* improve command execution and exit code handling ([00e0ea5](https://github.com/flanksource/clicky/commit/00e0ea5db72d59a98f5ab35808693385b435d72d))
* resolve all remaining test failures in exec package ([6e6dcaf](https://github.com/flanksource/clicky/commit/6e6dcafdac16a1cccdc81c56e38a4bc04a1cbaae))


### 🔧 Maintenance

* test refactor ([cfba7a0](https://github.com/flanksource/clicky/commit/cfba7a05f08f432e405454badb71d84a0fb64daa))

## [1.9.0](https://github.com/flanksource/clicky/compare/v1.8.0...v1.9.0) (2025-10-27)


### ✨ Features

* new formatting helpers ([01b9ab0](https://github.com/flanksource/clicky/commit/01b9ab0c7d8e6fe10de256716acaace8c7f8620a))


### 🐛 Bug Fixes

* **formatters:** improve tree formatter error message with detailed info ([f6f425e](https://github.com/flanksource/clicky/commit/f6f425eb68fe0b1e51c3a6143a4fea163516a6f7))
* **formatters:** support slices of pointers in ToPrettyData ([51a3ecc](https://github.com/flanksource/clicky/commit/51a3ecc2a3cdcedbe3e8a91273dd1d83b4e37532))


### 🔧 Maintenance

* exec improvements ([19158a0](https://github.com/flanksource/clicky/commit/19158a0e5180b78c299371b0f78bfe71de5cc7a4))
* filter api ([f4b07bf](https://github.com/flanksource/clicky/commit/f4b07bfcd2c5c06e8d06ab26e6bd10e0fd845ce1))

## [1.8.0](https://github.com/flanksource/clicky/compare/v1.7.1...v1.8.0) (2025-10-24)


### ✨ Features

* **exec:** add verbosity-based stdout tee-ing to Process.Run ([3ba991e](https://github.com/flanksource/clicky/commit/3ba991e0fc0c5fd9b88ac6b8a44c9c2d191eacb3))
* **task:** add ClearLogs method to Task ([d3f4e23](https://github.com/flanksource/clicky/commit/d3f4e23b08346e3b5931249682f75dc66e96bdcb))


### 🔧 Maintenance

* misc fixes ([7b2616b](https://github.com/flanksource/clicky/commit/7b2616bf72e190452228061449fc46c4ae35eaa0))

## [1.7.1](https://github.com/flanksource/clicky/compare/v1.7.0...v1.7.1) (2025-10-16)


### 🔧 Maintenance

* fix docs ([38987fa](https://github.com/flanksource/clicky/commit/38987fa97e18ee48b34c00da8c003b2530db6c64))

### ✨ Features

* add clicky.CodeBlock/Map/Collapsed ([2fcda9a](https://github.com/flanksource/clicky/commit/2fcda9aef927b6a45fd1c2d84f738732fa90d68c))


### 🐛 Bug Fixes

* formatting issues ([a9cf960](https://github.com/flanksource/clicky/commit/a9cf9604eab846c447724e2b49493a9e0a5e3ebe))
* formatting issues ([df0fffe](https://github.com/flanksource/clicky/commit/df0fffe8db3c406073bee305e94ccc476c362aa0))


### 🔧 Maintenance

* add pdf build tag ([44117f5](https://github.com/flanksource/clicky/commit/44117f55e152d75a7b673de2917f2723dbb736cc))
* fix nested rendering ([9fec288](https://github.com/flanksource/clicky/commit/9fec2886491b426da8adc8d79528fd2debc90437))
* fix task rendering ([72a0aa6](https://github.com/flanksource/clicky/commit/72a0aa6bd971c80cdb79f30c2266f13ff786b4ce))
* fix test report ([f3e879a](https://github.com/flanksource/clicky/commit/f3e879ab60a35be17adce03a53cccd52ee0c49eb))

## [1.5.0](https://github.com/flanksource/clicky/compare/v1.4.0...v1.5.0) (2025-10-03)


### ✅ Tests

* add comprehensive uber-demo integration tests for all formats ([ce4da59](https://github.com/flanksource/clicky/commit/ce4da59ec233984ad33f20240d3ab8556213bb52))


### ✨ Features

* add array loading from file/stdin in args parser ([1d2a0a4](https://github.com/flanksource/clicky/commit/1d2a0a4f012456a49f8dd9927215a9bca7f432a2))
* add cobra command ([f98f64e](https://github.com/flanksource/clicky/commit/f98f64e1489a8dc7ab87adf3ba3b149e04dae8b8))


### 🐛 Bug Fixes

* populate TableOptions.Fields for HTML table rendering ([04b593a](https://github.com/flanksource/clicky/commit/04b593a68ea1a9dfa4197f767fcc3e0a9d1cdf80))
* preserve pretty tag formatting for nested structs in slices/maps ([ac064a5](https://github.com/flanksource/clicky/commit/ac064a52dd10de05ace67fc8bbedced517ad3aaa))

## [1.4.0](https://github.com/flanksource/clicky/compare/v1.3.1...v1.4.0) (2025-09-30)


### ✨ Features

* add api.Code with chroma syntax highlighting ([978e839](https://github.com/flanksource/clicky/commit/978e83955532cb54e91a87505bee0faed58865eb))


### 🐛 Bug Fixes

* default yaml to use json tags ([5c11b99](https://github.com/flanksource/clicky/commit/5c11b993d29c19cf8ca3e57d57b82f65a50916fd))
* tree printing in html ([179551a](https://github.com/flanksource/clicky/commit/179551adaa04898ab2756532fedb08e255fde743))


### 🔧 Maintenance

* add icons ([a48d833](https://github.com/flanksource/clicky/commit/a48d8339afb8480b10f63123e2a9a10f03932eba))
* include iconify script ([9bcd758](https://github.com/flanksource/clicky/commit/9bcd758f85320603d5f820883dfd927e5405acf5))

## [1.3.1](https://github.com/flanksource/clicky/compare/v1.3.0...v1.3.1) (2025-09-29)


### 🔧 Maintenance

* release ([c7c7fe8](https://github.com/flanksource/clicky/commit/c7c7fe83a5a3ac395ee7387fdbd4346c5b3c56b3))

## [1.3.0](https://github.com/flanksource/clicky/compare/v1.2.1...v1.3.0) (2025-09-29)


### ✨ Features

* add echo middleware helper ([61fa1a4](https://github.com/flanksource/clicky/commit/61fa1a43872da3b695267b08a4d3539649d277fe))
* add type-safe unit conversions for PDF font metrics and margins ([dbb575c](https://github.com/flanksource/clicky/commit/dbb575cce577a5f45bd17ffe47060a2ba2b6d88d))


### 🐛 Bug Fixes

* correct drawCellText method calls in table tests ([00983e5](https://github.com/flanksource/clicky/commit/00983e515744164b7ce7dbbbfd53689c4c21a933))
* pdf formatting fixes ([9fdce42](https://github.com/flanksource/clicky/commit/9fdce42ad45f9979fb93bcaf6c64b64df3701e4f))


### 🔧 Maintenance

* misc ([805185c](https://github.com/flanksource/clicky/commit/805185ccf2bed46fc3976092f8addfff6717ef69))
* tailwind improvement ([b177b9b](https://github.com/flanksource/clicky/commit/b177b9b327a87a93cb8f801d385374b635fcc000))
* tailwind style improvements ([7c6876a](https://github.com/flanksource/clicky/commit/7c6876a0e60ea2bf86047b5821aa5e2495c7908d))
* update tailwind tests ([c4304af](https://github.com/flanksource/clicky/commit/c4304afbda6ec3dbfe6a8c4b354d752b9854a2e0))

## [1.2.1](https://github.com/flanksource/clicky/compare/v1.2.0...v1.2.1) (2025-09-28)


### 🐛 Bug Fixes

* task failures ([177a1e6](https://github.com/flanksource/clicky/commit/177a1e69df137833e3699db9ee5caadd0c506312))

## [1.2.0](https://github.com/flanksource/clicky/compare/v1.1.1...v1.2.0) (2025-09-22)


### ♻️ Code Refactoring

* extract MCP logic into generic RPC package ([03950c3](https://github.com/flanksource/clicky/commit/03950c32db238c89d1114b099db44f096d06bcea))


### ✨ Features

* add args parser ([bca5105](https://github.com/flanksource/clicky/commit/bca510575faec7053b3dc17f10c9cbec215b1b46))
* add openapi server ([b4cfac3](https://github.com/flanksource/clicky/commit/b4cfac3cf426c3ddb0119a12af7df757fa163035))
* add openapi server ([879897b](https://github.com/flanksource/clicky/commit/879897b7b6bc5913d99b7286b945ea77b1d3ef51))


### 🐛 Bug Fixes

* linting issues ([b622469](https://github.com/flanksource/clicky/commit/b622469f80cd046c0b075ec38e601c674ed4644a))


### 🔧 Maintenance

* add openapi html ([a3833bc](https://github.com/flanksource/clicky/commit/a3833bc93fa704abd78cd082c00d8cb381627a61))
* bump golangci-lint action ([e8ce19d](https://github.com/flanksource/clicky/commit/e8ce19db9d797801ef3a1fa940d810b8e3fbc7aa))
* go mod tidy ([3656a9f](https://github.com/flanksource/clicky/commit/3656a9f49f688572df3e42794f7f4a54b088aa86))
* update lint workflows ([b2b34fe](https://github.com/flanksource/clicky/commit/b2b34fe585a1b92125205b06917293f5d630eb81))

## [1.1.1](https://github.com/flanksource/clicky/compare/v1.1.0...v1.1.1) (2025-09-16)


### 🐛 Bug Fixes

* html table labels ([27cefa6](https://github.com/flanksource/clicky/commit/27cefa6317380ca48d111a318556c3dd9de7d348))


### 🔧 Maintenance

* fix race conditions ([91a4cc4](https://github.com/flanksource/clicky/commit/91a4cc406802fbe209f8854f2bd0a9c54157130e))
* fix tests ([8a61fe7](https://github.com/flanksource/clicky/commit/8a61fe783e53350f87875ebf03dab524790db903))
* pdf builder improvements ([39e9004](https://github.com/flanksource/clicky/commit/39e90044874181ec9a728c836cc60cf633a6cab6))

## [1.1.0](https://github.com/flanksource/clicky/compare/v1.0.0...v1.1.0) (2025-09-01)


### ✨ Features

* add task group concurrency ([a93beb0](https://github.com/flanksource/clicky/commit/a93beb036d272e07dac6fa21c55200be9f859c3f))


### 🔧 Maintenance

* fix formatting ([a4ca282](https://github.com/flanksource/clicky/commit/a4ca28264e1a703194500820ccea41cac5fe5a58))
* fix tests ([df8d060](https://github.com/flanksource/clicky/commit/df8d060d6a85086548292196872f00a10ec56abc))
* gofmt ([9ec904e](https://github.com/flanksource/clicky/commit/9ec904e67dd5685ed71383409313175828478681))
* make task manager private ([e6604e6](https://github.com/flanksource/clicky/commit/e6604e6169aa0801a76277740416cc39152c149a))

## 1.0.0 (2025-08-27)


### ♻️ Code Refactoring

* implement FormatManager interface and move struct tag parsing to shared parser ([6a5c4b6](https://github.com/flanksource/clicky/commit/6a5c4b618d9a13048a86cc4f8148c1a5173ef9e8))
* migrate PDF generation from fpdf to Maroto v2 ([ab91366](https://github.com/flanksource/clicky/commit/ab913664f111b0e3d3e8098dfe3f284d6a7e30a9))
* replace go-rod with go-playwright for PDF generation ([e0bbb34](https://github.com/flanksource/clicky/commit/e0bbb3473180b95e70523765edcf870bbd48159b))


### ✨ Features

* add --dump-schema flag for debugging formatting issues ([a1cda79](https://github.com/flanksource/clicky/commit/a1cda798d4da04b3019aebf3447ec35445bb00cc))
* add built-in task deduplication and dependency scanner with caching ([c8b1575](https://github.com/flanksource/clicky/commit/c8b157546c8a165f036d680ba274b87e8f1168a1))
* add semantic release workflow and fix GitHub CI/CD ([d064bd3](https://github.com/flanksource/clicky/commit/d064bd3dca222f8edf20f18853b3ba8321d39b36))
* implement api.ResolveStyles and comprehensive PDF widget system ([42add34](https://github.com/flanksource/clicky/commit/42add34a63583a7e90fff6f73870f12a2d92e856))
* implement PDF text extraction and error detection ([efd5ad6](https://github.com/flanksource/clicky/commit/efd5ad6a858a97cd166607c6d7275fd2293f7e52))
* integrate SVG conversion directly into Image widget ([414dbb3](https://github.com/flanksource/clicky/commit/414dbb34bf393670b747f0cecb89a8974d5ea681))


### 🐛 Bug Fixes

* apply --no-progress and --no-color flags correctly, use less aggressive screen clearing ([d739fc5](https://github.com/flanksource/clicky/commit/d739fc56acf4a382b5e1b14b966fe8212091447e))
* markdown ([aef12eb](https://github.com/flanksource/clicky/commit/aef12ebe342d3bca1f961bfdb979200a8c42ed2f))
* remove mutex lock from Duration() method to prevent deadlock ([61da792](https://github.com/flanksource/clicky/commit/61da792e071d7a54f812075e9acce2a605e3d039))
* simplify schema.go formatting to delegate to format manager ([fda030b](https://github.com/flanksource/clicky/commit/fda030bcad7a0bdb21aa0797065419ac7e41c4c4))


### 🔧 Maintenance

* build fixes ([ece7cb0](https://github.com/flanksource/clicky/commit/ece7cb028372c66f78f373186e5271b23aa0cc84))
