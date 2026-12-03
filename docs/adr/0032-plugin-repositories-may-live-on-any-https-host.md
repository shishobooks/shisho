# Plugin repositories may live on any HTTPS host

An admin-added plugin repository's index may be at any `https://` URL, and the plugin ZIPs it lists must be on the same host as the index. GitHub keeps its own pairing, with the index on `raw.githubusercontent.com` and the ZIPs on `github.com`, because GitHub serves raw files and releases from different hosts. The official repository stays on GitHub. Plain `http://` is still refused, and every ZIP must still match the SHA256 in its index. The same-host rule applies to the ZIP URL the index lists, not to where its download redirects, since GitHub and other forges serve release files from another host; the SHA256 is what covers the bytes. Before this, both the index and the ZIPs had to be on GitHub, so a plugin hosted on GitLab, Codeberg, Bitbucket, or a self-hosted forge could only be copied into the local plugin directory by hand.

## Considered options

- **A fixed list of forges.** Rejected. It cannot cover self-hosted Forgejo or Gitea, which is the main reason to leave GitHub, and the list would need a release for every new forge.
- **ZIPs on any host.** Rejected. Tying ZIPs to the index's host means whoever controls the index controls where code comes from, so adding a repository trusts one host, not every host an index names.
- **Signing in to private forges.** Deferred. A forge reachable only on the server's own network can serve a public repository, which covers the self-hosted case without Shisho storing forge tokens.

## Consequences

Adding a repository is now the decision to trust its host, so the admin who adds one is the only check. Repository fetches still refuse link-local and cloud metadata addresses, while allowing the server's own network so a self-hosted forge works. The rule applies to repositories already added, and none of them change behavior, because every one of them is on GitHub today.
