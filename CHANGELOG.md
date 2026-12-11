<!--
SPDX-FileCopyrightText: 2025 Deutsche Telekom IT GmbH

SPDX-License-Identifier: CC-BY-4.0
-->

# Changelog

## [v0.6.0](https://github.com/telekom/sparrow/releases/tag/v0.6.0) (Unreleased)

### Breaking changes

> [!WARNING]
> These changes may need action before you upgrade.

* Container images and Helm charts are published to GHCR only:
  `ghcr.io/telekom/sparrow` and `oci://ghcr.io/telekom/charts/sparrow`.
  `mtr.devops.telekom.de/sparrow` no longer receives new releases
  ([#545][v0.6.0-545]).
* The GitLab target manager no longer sets a commit author, so GitLab uses the
  token owner. Commits in the targets repository no longer show
  `<name>@sparrow` as author; the sparrow name is in the commit message
  instead ([#541][v0.6.0-541]).
* A sparrow whose shutdown fails exits with a non-zero code. A clean shutdown
  is no longer logged as an error ([#541][v0.6.0-541]).
* If GitLab can't be reached or returns an error when looking up the default
  branch, the target manager now reports the error instead of silently using
  `main` ([#543][v0.6.0-543]).

### Features

* Optional instance metadata, exposed as the `sparrow_instance_info` metric
  ([#391][v0.6.0-391])
* The container image is published for `linux/amd64` and `linux/arm64`, with an
  SBOM attestation ([#556][v0.6.0-556])

### Bugfixes

* GitLab registrations no longer fail when signed web commits are enabled
  ([#541][v0.6.0-541])
* Global targets that leave the target list are no longer checked until the
  next restart ([#542][v0.6.0-542])
* A slow or unreachable GitLab no longer blocks the sparrow
  ([#543][v0.6.0-543])
* Targets removed from the configuration are no longer checked, and checks
  still running for them don't recreate their metrics ([#544][v0.6.0-544])
* Overlapping DNS check runs no longer race on a shared resolver
  ([#554][v0.6.0-554])
* The DNS timeout bounds each complete lookup attempt, including waiting for
  a response. Parent cancellation still applies and zero keeps the parent
  context's deadline ([#554][v0.6.0-554]).
* API responses have the correct content type and encoding failures return
  a clean 500 response instead of partial output ([#549][v0.6.0-549]).
* Global targets that differ from a configured target only in host case or a
  trailing `/` are no longer checked twice, and deleting a registration no
  longer sends file content to GitLab ([#555][v0.6.0-555])
* The target manager recognizes an existing registration case-insensitively,
  consistently with the DNS-name identity used when enriching targets
  ([#555][v0.6.0-555]).
* Release candidates no longer move the stable container aliases or publish
  the stable Helm chart ([#556][v0.6.0-556]).

### Maintenance

* Built with Go 1.27 and updated dependencies, including the move to
  `go.yaml.in/yaml/v4` ([#548][v0.6.0-548], [#549][v0.6.0-549])
* The GitHub release links to this changelog below the generated release
  notes
* Command help displays boolean flag values explicitly, for example
  `-h, --help[=true|false]`, following the pflag update ([#549][v0.6.0-549]).

[v0.6.0-391]: https://github.com/telekom/sparrow/pull/391
[v0.6.0-541]: https://github.com/telekom/sparrow/pull/541
[v0.6.0-542]: https://github.com/telekom/sparrow/pull/542
[v0.6.0-543]: https://github.com/telekom/sparrow/pull/543
[v0.6.0-544]: https://github.com/telekom/sparrow/pull/544
[v0.6.0-545]: https://github.com/telekom/sparrow/pull/545
[v0.6.0-548]: https://github.com/telekom/sparrow/pull/548
[v0.6.0-549]: https://github.com/telekom/sparrow/pull/549
[v0.6.0-554]: https://github.com/telekom/sparrow/pull/554
[v0.6.0-555]: https://github.com/telekom/sparrow/pull/555
[v0.6.0-556]: https://github.com/telekom/sparrow/pull/556

## [v0.5.1](https://github.com/telekom/sparrow/releases/tag/v0.5.1) (2025-12-19)

### Breaking changes

> [!WARNING]
> These changes may need action before you upgrade.

* The DNS check's API returns lowercase keys instead of capitalized keys, like
  the other checks. Ensure that your code handles this change
  ([#266][v0.5.1-266]).

### Maintenance

* Added this changelog

[v0.5.1-266]: https://github.com/telekom/sparrow/pull/266
