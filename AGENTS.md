# Agent instructions

ecstoolkit is a Go library for connecting to ECS containers. [README.md](README.md) describes the public packages.

## Before reporting work as done

Run `mise run check`. CI runs the same steps.

## Releasing

A release is a signed tag on `main` and a GitHub release with notes. `gh` defaults to the upstream repository in this fork, so pass `--repo steveh/ecstoolkit` to every `gh` command.

1. Run `mise run check` on the commit to release.
2. Choose the version. Before v1.0.0, a new feature or a breaking change raises the minor version, and a fix raises the patch version.
3. Tag the commit and push the tag: `git tag -a vX.Y.Z -m vX.Y.Z` then `git push origin vX.Y.Z`.
4. Write the release notes to a file. Start with one or two sentences on what the release means for a caller. Follow with the sections that apply: Breaking changes, Added, Changed, Fixed, Known limit. Describe changes to the public packages and to behaviour; leave out tests and tooling. End with the compare link: `**Full changelog**: https://github.com/steveh/ecstoolkit/compare/vA.B.C...vX.Y.Z`.
5. Publish the release: `gh release create vX.Y.Z --repo steveh/ecstoolkit --verify-tag --title vX.Y.Z --notes-file <file>`.
