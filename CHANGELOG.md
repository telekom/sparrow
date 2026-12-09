<!--
SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH

SPDX-License-Identifier: CC-BY-4.0
-->

# Changelog

## [v0.6.0](https://github.com/telekom/sparrow/releases/tag/v0.6.0) (2026-12-09)

⚠️ This release changes behaviour you may rely on. Check these before upgrading:

* Container images and Helm charts are published to GHCR only:
  `ghcr.io/telekom/sparrow` and `oci://ghcr.io/telekom/charts/sparrow`.
  `mtr.devops.telekom.de/sparrow` no longer receives new releases
  ([#545][pr-545]).
* The GitLab target manager no longer sets a commit author, so GitLab uses the
  token owner. Commits in the targets repository no longer show
  `<name>@sparrow` as author; the sparrow name is in the commit message
  instead ([#541][pr-541]).
* A sparrow whose shutdown fails exits with a non-zero code. A clean shutdown
  is no longer logged as an error ([#541][pr-541]).
* If GitLab can't be reached or returns an error when looking up the default
  branch, the target manager now reports the error instead of silently using
  `main` ([#543][pr-543]).

* [FEATURE] Optional instance metadata, exposed as the `sparrow_instance_info`
  metric ([#391][pr-391])
* [BUGFIX] GitLab registrations no longer fail when signed web commits are
  enabled ([#541][pr-541])
* [BUGFIX] Global targets that leave the target list are no longer checked
  until the next restart ([#542][pr-542])
* [BUGFIX] A slow or unreachable GitLab no longer blocks the sparrow
  ([#543][pr-543])
* [BUGFIX] Targets removed from the configuration are no longer checked, and
  checks still running for them don't recreate their metrics ([#544][pr-544])
* [BUGFIX] Overlapping DNS check runs no longer race on a shared resolver
  ([#554][pr-554])
* [BUGFIX] Global targets that differ from a configured target only in host
  case or a trailing `/` are no longer checked twice, and deleting a
  registration no longer sends file content to GitLab ([#555][pr-555])
* [ENHANCEMENT] Built with Go 1.27 and updated dependencies, including the move
  to `go.yaml.in/yaml/v4` ([#548][pr-548], [#549][pr-549])
* [ENHANCEMENT] The GitHub release links to this changelog

## [v0.5.1](https://github.com/telekom/sparrow/releases/tag/v0.5.1) (2025-12-19)

⚠️ The DNS check's API returns lowercase keys instead of capitalized keys.
Ensure that your code handles this change.

* [ENHANCEMENT] Added this changelog
* [BUGFIX] The DNS check's API returns lowercase keys, like the other checks
  ([#266][pr-266])

[pr-266]: https://github.com/telekom/sparrow/pull/266
[pr-391]: https://github.com/telekom/sparrow/pull/391
[pr-541]: https://github.com/telekom/sparrow/pull/541
[pr-542]: https://github.com/telekom/sparrow/pull/542
[pr-543]: https://github.com/telekom/sparrow/pull/543
[pr-544]: https://github.com/telekom/sparrow/pull/544
[pr-545]: https://github.com/telekom/sparrow/pull/545
[pr-548]: https://github.com/telekom/sparrow/pull/548
[pr-549]: https://github.com/telekom/sparrow/pull/549
[pr-554]: https://github.com/telekom/sparrow/pull/554
[pr-555]: https://github.com/telekom/sparrow/pull/555
