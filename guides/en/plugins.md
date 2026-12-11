# Plugin ecosystem and Dongpian guide

[Back to README](../../README.en.md) · [简体中文](../plugins.md)

Starting in `v0.3.1`, MyDouyin ships a pure-Go TypeScript plugin runtime powered by [`moejs`](https://github.com/MoeForge/moejs) alongside an on-demand **Plugin Market** across desktop, headless companion, and Android TV. Third-party site plugins that you do not install never execute locally and generate zero network traffic.

---

## Plugin Market and management

- **In-app management**: Browse, install, hide, or uninstall third-party plugins from the top-bar brand switcher or **Settings > Plugin Market**.
- **Background update indicator**: Checks installed plugins for updates automatically, shows a red dot indicator in the top bar and settings, and supports one-click **Update all** with clean local replacement.
- **Mode group placement**: Installed plugins register into the content group declared in their manifest (for example, VOD plugins join the Series & Movies group under `Cmd+4` / `Ctrl+4`), integrating with cross-source search, unified global history, and AI subtitles.

---

## RedNote on desktop

Install **RedNote** in **Settings → Plugin Market** and open it under **Short video**. Explore lays out posts at their original proportions. Select Explore again to refresh the current channel. Open a post to read its text and browse the photos. Click a side margin or the back arrow to return to the same place. Scroll vertically over a playing video to switch to the next video in that list.

Use the account button to sign in through RedNote. The toolbar displays the current viewer’s avatar and name when available. Following reads the official feed or the published posts of authors in the viewer’s following list. Me displays the current profile and available tabs. Likes, saves and follows use the active RedNote session. RedNote may request sign-in or verification for some content.

---

## CLI plugin management

Manage plugins from the terminal using the desktop CLI:

```sh
# List available Plugin Market entries and install status
mydouyin plugin market

# List currently installed plugins
mydouyin plugin list

# Install from Plugin Market, direct URL / GitHub, or local directory
mydouyin plugin install dongpian
mydouyin plugin install <URL-or-local-dir>

# Uninstall a plugin
mydouyin plugin remove dongpian

# Verify manifest, channels, and lifecycle (add --probe to test home feed)
mydouyin plugin verify dongpian --probe

# Jump straight into Dongpian search from CLI
mydouyin dp 凡人修仙传
```
