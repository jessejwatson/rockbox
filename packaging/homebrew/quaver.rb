# SPDX-License-Identifier: GPL-2.0-or-later
#
# Homebrew formula TEMPLATE for the Quaver companion (stable channel). The
# real formula lives in the tap (jessejwatson/homebrew-tap) as
# Formula/quaver.rb. tools/quaver-tap-update.sh renders it and pushes it;
# the @PLACEHOLDERS@ are:
#
#   @VERSION@      release version without the leading "v", e.g. 1.0.0
#   @URL_BASE@     release download base, e.g.
#                  https://github.com/<owner>/<repo>/releases/download/v1.0.0
#   @SHA256@       sha256 of quaver-companion-@VERSION@.tar.gz (from SHA256SUMS)
#   @UPDATE_FEED@  firmware update feed, e.g.
#                  https://api.github.com/repos/<owner>/<repo>/releases/latest
#   @HOMEPAGE@     project page, e.g. https://github.com/<owner>/<repo>
#
# The tarball is the companion/ folder only (go.mod at its root), so Homebrew
# doesn't download the whole Rockbox tree. Building from source avoids
# Gatekeeper quarantine problems on macOS.
class Quaver < Formula
  desc "Sync a Navidrome library to a Quaver (Rockbox) music player"
  homepage "@HOMEPAGE@"
  url "@URL_BASE@/quaver-companion-@VERSION@.tar.gz"
  version "@VERSION@"
  sha256 "@SHA256@"
  license "GPL-2.0-or-later"

  depends_on "go" => :build

  conflicts_with "quaver-beta", because: "both install the `quaver` binary"

  def install
    ldflags = %W[
      -s -w
      -X main.Version=#{version}
      -X quaver/internal/config.DefaultUpdateFeed=@UPDATE_FEED@
    ]
    system "go", "build", *std_go_args(output: bin/"quaver", ldflags:), "./cmd/quaver"
  end

  def caveats
    <<~EOS
      Run `quaver` to add your Navidrome server and set up your card.
      To sync automatically whenever the card is plugged in:
        brew services start quaver
      After `brew upgrade quaver`, the background agent restarts itself as
      the new version within 5 minutes, or before its next sync (never in
      the middle of one). To restart it at once (and once after the upgrade
      that brings this, since an older agent doesn't restart itself):
        brew services restart quaver
      On a Linux server without a desktop (over SSH), run instead
        quaver agent install
      which also keeps the agent running after you log out, and see
      "Linux server (headless)" in docs/quaver/INSTALL.md.
    EOS
  end

  service do
    run [opt_bin/"quaver", "agent"]
    keep_alive true
    log_path var/"log/quaver-agent.log"
    error_log_path var/"log/quaver-agent.log"
  end

  test do
    assert_match "quaver #{version} (channel stable)", shell_output("#{bin}/quaver version")
  end
end
