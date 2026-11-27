# Gitea Plus

A small Go program that generates public profile statistics. Gitea serves the JSON and embedded CSS/JavaScript itself. No HTTP listener, authentication token, OAuth, reverse proxy, database server or changes to Gitea's source are needed.

## What is counted

- A calendar of unique commits attributed to each public account, reachable from the default branches of its public, owned, non-fork, non-pull-mirror repositories, for the last 365 UTC dates.
- Repository language composition from Gitea's anonymous languages endpoint (not a measurement of personally authored code).
- Weekly additions/deletions for those commits, excluding merge commits and binary files; rename detection is disabled. These are Git line counts, not a measure of productivity.

The generator discovers accounts/repositories and pins branch tips through Gitea's anonymous API, then reads the matching local bare Git repositories. It checks each distinct in-window author email against Gitea's commit API once per run, so linked secondary emails work. Only unresolved authors can fall back to the profile's public email/name/login. Unrelated authors are ignored. Git author metadata is not proof of identity. No author emails are exported. Imported repositories not marked as forks can be excluded in configuration.

The worker walks metadata locally on each run; it never repeatedly downloads full commit pages in the normal CLI path. Diffs are calculated only for attributed non-merge commits in the window and cached by commit SHA in the private systemd state directory. On a large first scan, many distinct authors can still require API requests. Language totals are refreshed each run. Missing history or diff data marks only affected metrics partial. Diagnostic details go to journald rather than visitors' profiles.

## Build and upgrade

Requires the Go version in `go.mod`, Git, Linux, and an anonymously accessible Gitea API. For a source overlay, extract at the root of your existing checkout (not into a nested directory). Review `git diff`, then run:

```sh
go test ./...
go vet ./...
CGO_ENABLED=0 go build -trimpath -o gitea-plus ./cmd/gitea-plus
```

### Installation on Arch Linux / Prometheus

These commands assume Gitea's service user/group is `gitea`, repository root `/var/lib/gitea/repositories`, and custom directory `/var/lib/gitea/custom`. Adjust if yours differ. Run from the project checkout after building. Stop the old generator before replacing it. Back up the existing config and custom header if you have manually modified them.

```sh
sudo systemctl stop gitea-plus.timer gitea-plus.service
sudo install -Dm755 gitea-plus /usr/local/bin/gitea-plus
sudo install -d -m0750 -o root -g gitea /etc/gitea-plus
if ! sudo test -f /etc/gitea-plus/config.toml; then
    sudo install -m0640 -o root -g gitea config.example.toml /etc/gitea-plus/config.toml
fi
sudo chown root:gitea /etc/gitea-plus/config.toml
sudo chmod 0640 /etc/gitea-plus/config.toml
```

If this is a new installation the first stop command may report that the units don't exist; proceed if so. Check the configuration:

```toml
[gitea]
base_url = "http://127.0.0.1:3000"
custom_dir = "/var/lib/gitea/custom"
repository_root = "/var/lib/gitea/repositories"
exclude_repositories = []
```

Existing two-key configurations work: `repository_root` defaults to `repositories` next to `custom_dir`, and exclusions default to none. Exclusions are exact `owner/repository` names, case-insensitive. Do not use credentials in the URL. Configure the actual local repository root if it differs.

Install embedded frontend files and the existing managed template hook. The installer preserves unrelated header content and refuses conflicting markers. Only the extension-owned asset directory changes ownership, not Gitea's database or repositories.

```sh
sudo /usr/local/bin/gitea-plus install --config /etc/gitea-plus/config.toml
sudo chown -R gitea:gitea /var/lib/gitea/custom/public/assets/gitea-plus
sudo install -m0644 contrib/gitea-plus.service /etc/systemd/system/gitea-plus.service
sudo install -m0644 contrib/gitea-plus.timer /etc/systemd/system/gitea-plus.timer
sudo systemctl daemon-reload
sudo systemctl restart gitea
sudo systemctl start gitea-plus.service
sudo systemctl enable --now gitea-plus.timer
```

A first generation may take longer than later scans. The oneshot service has a 15-minute timeout, runs as the existing Gitea account so it can read the bare repositories, uses `ProtectSystem=strict`, and writes only the managed assets and its systemd state directory. If your initial scan times out, inspect the journal and adjust the timeout if appropriate. It does not require write access to the repository tree.

Inspect status:

```sh
sudo journalctl -u gitea-plus.service -n 100 --no-pager
systemctl list-timers gitea-plus.timer
curl -fsS http://127.0.0.1:3000/assets/gitea-plus/index.json
```

Hard-refresh the profile after installing new assets. Gitea itself still serves every page.

## Privacy and refresh behavior

Only anonymously visible eligible repositories are considered. The local Git reader pins the public default branch's exact API SHA, never scans all refs, does not run hooks or external diff/textconv commands, and checks visibility again before publication. Published JSON consists of aggregates. The service nonetheless runs as `gitea` and can read the repository store; treat the binary as trusted local code. The private cache and source manifest are under `/var/lib/gitea-plus` (systemd `StateDirectory`, mode 0700), not the public asset tree. The manifest binds each output file to its source list and SHA-256 content digest. A valid old snapshot is retained during normal regeneration; unknown or changed visibility causes removal. If visibility cannot be established during an outage, outputs are removed rather than risking disclosure. The first upgrade has no trusted manifest, so previous outputs may be removed once. Changes to visibility are only detected during a refresh. Static files cannot guarantee immediate revocation, and existing browser/proxy caches cannot be recalled. Do not use this on data that requires instantaneous visibility enforcement. If necessary stop the timer, remove generated `u-*.json` and `index.json`, and clear any proxy cache before changing visibility.

No extra web routes or ports are required. This version assumes Gitea is mounted at the domain root, as in the existing project. It does not support subpath installs without adjusting the original template hook.

## Testing

Run `go test ./...` on your complete checkout. The added `TestLocalScan` creates a real Git repository, tests a linked secondary email, ignores a different linked author with an identical display name and out-of-window commits, verifies the line totals, cache reuse data and path validation. The existing generator tests still exercise the API-only library path (not selected by the CLI configuration). The new frontend uses SVG charts, the original theme's variables, and native static fetches; it is placed under the README or under the profile navigation for profiles with no README.

The source overlay was prepared from GitHub's public raw files; the complete clone was blocked in the preparation environment. The local collector test and vet passed against a temporary interface-compatible harness using Go 1.23; the real checkout uses the Go version in `go.mod` and must be tested there. JavaScript syntax and isolated Chromium rendering with mock profile markup and JSON passed. The live Gitea 28.4.0 instance and complete repository test suite were not available. No mock harness files or generated sample data are included in this overlay.

## Rollback

Stop the timer, rebuild/install the previous revision, reinstall its embedded frontend, restore its unit and configuration if changed, and restart Gitea. The extension does not modify Git history, repository contents or the Gitea database. To disable the extension entirely, remove only its managed header block and its owned assets after stopping the timer.
