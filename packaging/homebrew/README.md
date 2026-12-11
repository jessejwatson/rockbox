# Homebrew packaging

`quaver.rb` (stable) and `quaver-beta.rb` (beta) are **templates** for the
formulas in the tap, [jessejwatson/homebrew-tap](https://github.com/jessejwatson/homebrew-tap)
(`Formula/quaver.rb` and `Formula/quaver-beta.rb`).

| Formula | Install | Firmware channel |
| --- | --- | --- |
| `quaver` | `brew install jessejwatson/tap/quaver` | stable: GitHub `/releases/latest` (no prereleases) |
| `quaver-beta` | `brew install jessejwatson/tap/quaver-beta` | beta: the newest non-draft release by semver, prerelease or not |

Both build the same companion source from `quaver-companion-<version>.tar.gz`
and install a `quaver` binary, so they conflict with each other. The beta
formula adds `-X quaver/internal/config.DefaultChannel=beta`. A user can
override the channel with `channel: stable|beta` in `~/.config/quaver/config.yaml`.

## Releasing

1. `tools/quaver-release.sh <version>` produces `quaver-companion-<version>.tar.gz`,
   the firmware zip and `SHA256SUMS`. Upload them to the GitHub release
   `v<version>`. Mark betas (`-beta.N`) as prereleases.
2. Update the tap:

   ```sh
   TAP_TOKEN=... tools/quaver-tap-update.sh beta 0.2.0-beta.1 \
       "$(grep quaver-companion SHA256SUMS | cut -d' ' -f1)" \
       https://github.com/jessejwatson/rockbox/releases/download/v0.2.0-beta.1
   ```

   Use `stable` and `Formula/quaver.rb` for a stable release. Add `--dry-run`
   to print the rendered formula without a token. The script does nothing if
   the formula is unchanged. See the header of the script for the environment
   variables.
3. Check: `brew install --build-from-source jessejwatson/tap/quaver-beta`,
   `brew test quaver-beta`, `brew audit --strict quaver-beta`.

The service block runs `quaver agent`, which syncs a card whenever one is
plugged in (`brew services start quaver` or `quaver-beta`). The agent's own log
is `$(brew --prefix)/var/log/quaver-agent.log` (or `quaver-beta-agent.log`).
Sync logs are in `~/Library/Logs/quaver/` (macOS) or `~/.local/state/quaver/` (Linux).
