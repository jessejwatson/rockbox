# Homebrew packaging

`quaver.rb` is a **template** for the formula in the Quaver Homebrew tap.

For each release:

1. Run `tools/quaver-release.sh <version>`. It produces `quaver-companion-<version>.tar.gz` (the `companion/` folder, with `go.mod` at the top level of the archive or one directory down) and `SHA256SUMS`.
2. Upload the assets to the release.
3. Copy `quaver.rb` to the tap as `Formula/quaver.rb` and fill in `@VERSION@`, `@URL_BASE@`, `@SHA256@` and `@UPDATE_FEED@`. For example:

   ```sh
   sed -e "s|@VERSION@|1.0.0|g" \
       -e "s|@URL_BASE@|https://git.example.com/OWNER/REPO/releases/download/v1.0.0|g" \
       -e "s|@SHA256@|$(grep quaver-companion SHA256SUMS | cut -d' ' -f1)|g" \
       -e "s|@UPDATE_FEED@|https://git.example.com/api/v1/repos/OWNER/REPO/releases/latest|g" \
       packaging/homebrew/quaver.rb > ../homebrew-tap/Formula/quaver.rb
   ```

4. Check it with `brew install --build-from-source ./Formula/quaver.rb`, `brew test quaver` and `brew audit --strict quaver`.

The service block runs `quaver agent`, which syncs a card whenever one is plugged in (`brew services start quaver`). The agent's own log is in `$(brew --prefix)/var/log/quaver-agent.log`, and sync logs are in `~/Library/Logs/quaver/` (macOS) or `~/.local/state/quaver/` (Linux).
