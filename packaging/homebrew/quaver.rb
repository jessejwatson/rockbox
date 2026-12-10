# SPDX-License-Identifier: GPL-2.0-or-later
#
# Homebrew formula TEMPLATE for the Quaver companion. The real formula lives in
# the Homebrew tap. For each release, copy this file to the tap as
# Formula/quaver.rb and replace the @PLACEHOLDERS@:
#
#   @VERSION@      release version without the leading "v", e.g. 1.0.0
#   @URL_BASE@     release download base, e.g.
#                  https://git.example.com/<owner>/<repo>/releases/download/v1.0.0
#   @SHA256@       sha256 of quaver-companion-@VERSION@.tar.gz (from SHA256SUMS)
#   @UPDATE_FEED@  default firmware update feed, e.g.
#                  https://git.example.com/api/v1/repos/<owner>/<repo>/releases/latest
#
# The tarball is the companion/ folder only (go.mod at its root), so Homebrew
# doesn't download the whole Rockbox tree. Building from source avoids
# Gatekeeper quarantine problems on macOS.
class Quaver < Formula
  desc "Sync a Navidrome library to a Quaver (Rockbox) music player"
  homepage "@URL_BASE@"
  url "@URL_BASE@/quaver-companion-@VERSION@.tar.gz"
  version "@VERSION@"
  sha256 "@SHA256@"
  license "GPL-2.0-or-later"

  depends_on "go" => :build

  def install
    ldflags = %W[
      -s -w
      -X main.Version=#{version}
      -X quaver/internal/config.DefaultUpdateFeed=@UPDATE_FEED@
    ]
    system "go", "build", *std_go_args(ldflags:), "./cmd/quaver"
  end

  def caveats
    <<~EOS
      Run `quaver` to add your Navidrome server and set up your card.
      To sync automatically whenever the card is plugged in:
        brew services start quaver
    EOS
  end

  service do
    run [opt_bin/"quaver", "agent"]
    keep_alive true
    log_path var/"log/quaver-agent.log"
    error_log_path var/"log/quaver-agent.log"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/quaver version")
  end
end
