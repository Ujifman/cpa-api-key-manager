# Api Key Manager for CLIProxyAPI

Create, copy, label, disable and delete client API keys from the CPA Management Center. Optionally sync labels to CPA Usage Keeper. The plugin uses CPA's Management API and the local CPA YAML file.

**Compatibility.** Linux amd64 or arm64, glibc 2.17 or newer, and a standalone CPA build with native plugin support. Integration tests use CPA v8.1.28. Use a single CPA instance. Api Key Manager becomes the exclusive client authentication provider. Do not combine it with another client authentication provider.

The interface supports English, Russian, Simplified Chinese, Traditional Chinese, Vietnamese, Korean and Turkish. Auto follows the CPA panel language when available, then your browser preferences, with English as the fallback. You can override the language in the plugin.

## Install from a release

Download `cpa-api-key-manager_<version>_linux_<arch>.zip` and `checksums.txt` from the same [GitHub release](https://github.com/Ujifman/cpa-api-key-manager/releases). Use the packaged ZIP under **Assets**. GitHub's source archives contain no compiled plugin.

Run `uname -m` on the CPA host. Select `amd64` for `x86_64` or `arm64` for `aarch64`. In a clean download directory, verify that the selected file is listed as `OK`, then extract it. Replace the example version and architecture with the ones you downloaded.

```sh
sha256sum --check --ignore-missing checksums.txt
unzip cpa-api-key-manager_0.5.0_linux_amd64.zip -d cpa-api-key-manager
cd cpa-api-key-manager
```

### Data directory

The store loads the library directly. The plugin and `install.sh` use the following order when choosing a directory at startup.

1. A nonempty `CPA_API_KEY_MANAGER_DATA_DIR` in the CPA process environment.
2. The optional `plugins.configs.cpa-api-key-manager.data-dir` in the CPA configuration.
3. `<plugins.dir>/data/api-key-manager`. For example, `plugins.dir: /srv/cpa/plugins` gives `/srv/cpa/plugins/data/api-key-manager`.

The plugin reads the local configuration named by `CPA_API_KEY_MANAGER_CONFIG`, the CPA `-config` or `--config` argument, or finally `config.yaml`. Leave the environment override unset for automatic detection. Both `-config file` and `-config=file` work. The default plugin root is `plugins`. Relative paths start at the CPA working directory. A leading `~` in a YAML path uses the service account's home directory. Restart CPA after changing paths.

Check the active directory in the plugin settings after signing in. The CPA account needs read and write access. Keep the directory private (mode `0700`) and restrict its files to `0600`.

### Install with systemd

Start with a running CPA service. Install Bash, Python 3 with PyYAML (`python3-yaml` on Debian) and `flock`. Run the following command from the extracted directory.

```sh
sudo bash install.sh
```

For another unit, run `sudo bash install.sh proxy.service`. Review the paths and the restart plan before confirming. A restart disconnects active clients.

Press Enter to accept the displayed directory or type an absolute path. Choosing the automatic path leaves `CPA_API_KEY_MANAGER_DATA_DIR` unset. A custom selection is saved in `90-api-key-manager.conf`. On upgrades, the prompt respects an existing service override.

The installer copies the library and enables the plugin in YAML. It checks the library hash in the running process and the effective data path. It creates no backups. During installation it keeps the original files open so it can restore them if verification fails. Once the installer exits, no rollback files remain.

- **First install.** When enabling the plugin changes the configuration, CPA can load it without restarting. The installer waits up to five seconds before falling back to a restart.
- **Upgrade.** Replacing a loaded library at the same path requires a restart. So does changing the service environment or adding a missing library when the YAML already enables it.
- **Repeat install.** If the exact build is loaded and the settings match, the installer exits without restarting.

A standard installation needs no systemd environment overrides. The installer reloads systemd only when it changes its own drop-in.

**Switching to automatic storage.** Stop CPA, back up your files and put `state.json`, `keeper.json` and `keeper-settings.json`, if present, in the new directory. Preserve ownership and permissions. A missing `state.json` loses existing access restrictions. Remove the old `CPA_API_KEY_MANAGER_DATA_DIR` assignment from the service drop-in and check for a YAML `data-dir` override. Remove `CPA_API_KEY_MANAGER_CONFIG` if CPA already specifies the same file with `-config`. Run `sudo systemctl daemon-reload` and start CPA with the updated library. Verify a previously disabled test key still gets HTTP 403. The plugin never moves files automatically.

### Manual installation

1. Stop CPA. Back up the configuration and data. Copy `cpa-api-key-manager.so` into `<plugins.dir>/linux/amd64/` or `<plugins.dir>/linux/arm64/`.
1. Verify the [data directory](#data-directory) and the path to the live CPA configuration. Set environment overrides only if needed.
1. Keep at least one client key in `access.api-keys` or the legacy `api-keys` list. Merge these entries into the existing configuration and restart CPA.

    ```yaml
    plugins:
      enabled: true
      dir: plugins
      configs:
        cpa-api-key-manager:
          enabled: true
    ```

### Install in Docker

Use a glibc-based CPA image with native plugins enabled. The example assumes the [upstream Compose layout](https://github.com/router-for-me/CLIProxyAPI/blob/main/docker-compose.yml), the `cli-proxy-api` service and an amd64 container. For arm64, use the arm64 ZIP and replace `amd64` in the path. Skip the systemd installer.

1. Run `docker compose stop cli-proxy-api` and back up your configuration and plugin data. Merge the manual installation settings above into the host's `config.yaml`.
1. From the Compose directory, copy the extracted library into the host's plugin volume. Use your existing volume path if it differs.

    ```sh
    mkdir -p plugins/linux/amd64
    mkdir -p -m 0700 plugins/data/api-key-manager
    cp /path/to/extracted/cpa-api-key-manager.so plugins/linux/amd64/
    ```

1. Merge these entries into the existing service. Keep the existing ports, authentication mounts and other settings. The CPA user must be able to read the library and write to the data directory.

    ```yaml
    services:
      cli-proxy-api:
        volumes:
        - ./config.yaml:/CLIProxyAPI/config.yaml
        - ./plugins:/CLIProxyAPI/plugins
    ```

1. Run `docker compose up -d --force-recreate cli-proxy-api` and check `docker compose logs --tail=100 cli-proxy-api` for plugin registration. Preserve the data directory on upgrades.

### Verify access

Open **Api Key Manager** in CPA or visit `/v0/resource/plugins/cpa-api-key-manager/ui` and enter your management key. Use HTTPS or localhost for key operations. Identify a disposable client key by its mask and the first eight SHA-256 characters. Disable it with the power button and verify that `/v1/models` returns HTTP 403 for that key. Re-enable it and confirm access returns.

- Search by label, visible key fragment or fingerprint. Use the pencil to edit a label, Enter to save and Esc to cancel.
- Generate a key or enter one yourself. Copying and deleting fetch the current list and verify the fingerprint. CPA deletes by index, so avoid concurrent edits by multiple administrators.
- Remembering login is optional. The browser stores an encrypted management key and a non-exportable Web Crypto key in IndexedDB. Same-origin scripts can still use them. Use only a trusted browser profile and sign out to forget the login.

## How Api Key Manager affects Keeper statistics

Clients keep using the same API keys. Once Api Key Manager handles authentication, CPA attributes new requests to the plugin. Keeper lists that usage separately from the key's earlier usage under CPA's built-in authentication. This happens even with label sync off. Syncing labels changes the display name without merging the two histories.

[CLIProxyAPI PR #9127](https://github.com/router-for-me/CLIProxyAPI/pull/9127) proposes a way for plugins to opt in to native key tracking. If CPA verifies that the keys match, Keeper can count new requests under the original key. The proposal leaves past records unchanged.

## Optional Keeper integration

**Why the plugin needs Keeper credentials.** Api Key Manager uses the Keeper URL and password only to sync labels in the background. It reads Keeper's key list and recent usage events to match requests, then updates the matching entry's display name (`keyAlias`). Keeper can collect statistics from CPA without these settings, and you can manage keys locally without them.

If Keeper requires sign-in, enter the **Keeper password** here. Never enter a CPA management key or a client API key in this field. If Keeper allows unauthenticated access, leave the password blank.

1. Connect [CPA Usage Keeper](https://github.com/willxup/cpa-usage-keeper) to the same CPA instance and enable `observability.usage.usage-statistics-enabled`. Sync is off by default.
1. Open Keeper settings in the plugin, enable label sync and enter the server URL as reachable from CPA, without `/api/v1`. Use HTTPS for remote servers. OIDC-only login is unsupported.
1. Save and restart CPA if prompted to register the usage subscription. Set a label and send a model request. Listing models alone creates no usage event. Check the indicator beside the label or click **Keeper** to retry.
1. If Keeper has a conflicting manual alias, clear it in Keeper and retry. Local labels allow 160 characters. Keeper accepts up to 128 without control characters.

The plugin matches request execution IDs against the last five hours of Keeper exports without sending client keys. After a restart a fresh request may be needed. Access controls and local labels keep working during Keeper outages.

Before the first save, `CPA_API_KEY_MANAGER_KEEPER_URL` and `CPA_API_KEY_MANAGER_KEEPER_PASSWORD_FILE` or `CPA_API_KEY_MANAGER_KEEPER_PASSWORD` supply defaults. The file takes priority. Saved settings override the URL and enable switch. An environment password remains available for the same URL until replaced or cleared. Re-enter the password after changing the URL. Disabling sync retains settings. Clear the password explicitly to remove it.

## Operational safeguards

- Each request reads the live YAML. Read failures deny access. Disabling a key affects new requests only. Enable authentication for WebSocket routes. If the plugin fails to load, native CPA authentication may allow disabled keys.
- Protect `state.json` and its backups. Without this file the plugin starts without restrictions. Labels and blocks follow the SHA-256 fingerprint, including when a key is re-added. Keep secrets out of plaintext labels.
- Restrict access to the data directory. It contains Keeper mappings in `keeper.json` and may contain a plaintext password in `keeper-settings.json` (mode `0600`).

## Build and release

With Docker BuildKit, run the same Linux build and integration checks as CI. The `release` target exports a ZIP and checksums. The `artifact` target exports just the library.

```sh
docker build --platform linux/amd64 --target release --output type=local,dest=dist/amd64 .
node tests/ui_i18n.cjs
```

Use `linux/arm64` and a separate output directory for ARM. Under emulation only, add `--build-arg GO_TEST_RACE=false` if ThreadSanitizer cannot map memory. The UI test requires Node.js 22+ and Chrome. See [CONTRIBUTING.md](CONTRIBUTING.md) for the test scope.

[GitHub Actions](https://github.com/Ujifman/cpa-api-key-manager/actions/workflows/ci.yml) tests pushes and pull requests. Untagged builds report `0.0.0-dev`. A manual workflow run only builds artifacts.

To publish a stable release, wait for CI to pass on the commit you want to release. From that commit, push a new `X.Y.Z` tag without a `v` prefix. For example, to release `0.8.2`, run

```sh
git tag 0.8.2
git push origin refs/tags/0.8.2
```

CI embeds the tag in the plugin and checks the version reported by CPA. After both native builds and all tests pass, CI creates the GitHub Release with both ZIPs and a combined `checksums.txt`. Leave release creation to CI.

## License

[MIT](LICENSE). The ZIP includes third-party notices. See [SECURITY.md](SECURITY.md) for private vulnerability reporting.

The ABI adapter is based on Account Watcher. Its original notice is in [ABI-LICENSE](ABI-LICENSE).
