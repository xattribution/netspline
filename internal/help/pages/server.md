---
title: Set up the self-hosted server
about: Your own server is one container on your NAS or a computer at home, with search, a file manager, share links and AI access. Start it, make the first login, open it to the internet, update it and back it up.
for: server
words: truenas app, custom app, install via yaml, docker run, setup key, first launch, server setup, nginx proxy manager, reverse proxy, public port, port 47823, port 47824, certificate warning, self signed, update server, back up server, restore, downgrade, go back to an older version, verify-public, uninstall
related: server-connect, server-app, server-settings, server-users
---

The server runs next to your files and never copies them. It's for people who have a NAS or a home server with Docker. It works alone. With [one more line](server-connect) your computers and phones sign in to it too.

## Get it running

**On TrueNAS:**

1. In the TrueNAS shell, run `stat -c '%u:%g' /mnt/tank/files` with the path of your own main folder. It prints two numbers, which say who owns the files.
2. Choose **Apps**, **Discover Apps**, the three dots, **Install via YAML**.
3. Paste the file `deploy/truenas-app.yaml` from the source. Two lines are marked `CHANGE`: put the two numbers in the first and your path in the second. Type `netspline` as the name.
4. Choose **Install**, and open `https://<address of the NAS>:47823`.

**On any other machine with Docker:**

```
curl -fsSL https://raw.githubusercontent.com/xattribution/netspline/main/install.sh | sudo bash -s -- install /path/to/your/files
```

The server only speaks HTTPS and makes its own certificate at first, so the browser warns you. At home you can accept it once.

## The first launch

1. Type the **Setup key**. It's in the container's log: `docker logs netspline`, or **Logs** on the app's page in TrueNAS.
2. Choose a **Username** and a **Password** with at least 10 characters. This is the first admin.
3. Under **Folders to show**, take out what nobody should find. What you leave out can't be searched, opened or shared.
4. Choose **Finish**.

   ![The setup page with the username, the password, the folders and Finish](web-setup)

If you have a public address already, such as `https://share.example.com`, type it under **Settings**, **Addresses**. Links and QR codes use it.

The first scan takes seconds for thousands of files and about half a minute for a few hundred thousand.

## Open it to the internet

It has two ports, both HTTPS:

| Port | What it serves | Open it? |
|---|---|---|
| 47823 | Everything: the app in the browser, search, settings, AI access | No. Keep it at home |
| 47824 | Links for other people. The app only if you turn it on, or under the [address for your devices](server-connect) | Yes, through your reverse proxy |

No proxy, or no way to open a port? [Use a Cloudflare tunnel](cloudflare-tunnel).

In Nginx Proxy Manager:

1. Add a **Proxy Host** for your name: scheme `https`, the address of the NAS, port `47824`.
2. Under **SSL**, request a certificate and turn on **Force SSL** and **HTTP/2**.
3. Copy `state/tls/netspline.crt` into the proxy's data folder, so the proxy can check that it talks to your server. If you set the server up with version 0.1.4 or earlier, the file is `burrow.crt`, and the lines in step 4 need `burrow` for `netspline` in both places.
4. Under **Advanced**, paste:

   ```
   client_max_body_size 0;
   proxy_request_buffering off;
   proxy_read_timeout 3600s;
   proxy_ssl_verify on;
   proxy_ssl_trusted_certificate /data/netspline.crt;
   proxy_ssl_name netspline;
   proxy_ssl_server_name on;
   proxy_ssl_protocols TLSv1.3;
   ```

5. Set `NETSPLINE_TRUSTED_PROXIES` to the proxy's address and start the container again. Without it, all visitors look like one, and the limits on wrong passwords count them together. **Settings** shows the address and the line to copy as soon as someone comes through a proxy that isn't named.

To check it from outside, run `docker run --rm ghcr.io/xattribution/netspline verify-public https://share.example.com`. It says what can be reached and what shouldn't be.

## Update it

Everything the server knows is in the state folder, so only the container is replaced. Links, devices, keys and sign-ins go on working.

| How you installed it | What to do |
|---|---|
| TrueNAS | **Apps**, your app, **Update**. If there's no update shown, run `sudo docker pull ghcr.io/xattribution/netspline:latest` in the shell, then stop and start the app |
| Docker Compose | `docker compose pull && docker compose up -d` |
| The install script | the same command as above with `update` in place of `install` and the path |

The version that runs is under **Settings**, **About**, with a link to the **Source code**.

**To go back**, put a version in place of `latest` in the image line, such as `:1.0.0`, and start again. An older version ignores what a newer one added.

## Back it up

Copy the whole state folder while the container is stopped. That's a full backup. Or, while it runs:

```
docker exec netspline netspline backup /state/backups/netspline.db
```

On TrueNAS put `sudo docker exec $(sudo docker ps -qf name=netspline)` in front instead. The file has the settings, users, links, tokens and the log of changes. It doesn't have your files, and not everything that belongs to [your devices](server-connect#back-it-up). Keep it private, because password hashes are in it.

To restore, stop the container, put the file in place of `netspline.db` in the state folder, delete `netspline.db-wal` and `netspline.db-shm` next to it, and start again. A server that was set up with version 0.1.4 or earlier has `burrow.db` there instead.

## What happens behind it

It's one program with one SQLite file. It reads the names, sizes and dates of your files into an index, watches for changes, and scans everything again every six hours. It works as the user in `user:` and can do with your files what that user can. With `:ro` at the end of the `/data` line it can't change anything.

## If something goes wrong

Look at `docker logs netspline` first.

| What you see | What to do |
|---|---|
| setup key required: it is printed in the container log | Type the key from the log. A new one is made at each start until the setup is done |
| setup key required | The same |
| already set up | Someone has finished the setup. Sign in, or [set a new password](server-users#when-a-password-is-lost-or-stolen) |
| No folders are mounted at /data yet. | The `/data` line in the settings doesn't lead to your files, or the user in `user:` can't read them |
| couldn't open the database …: … | The state folder has to belong to the user in `user:`, on a disk with room |
| self-signed certificate: … | It couldn't write its certificate. The same reason |
| tls certificate: … | Your own certificate or its key can't be read, or they don't belong together |
| set both NETSPLINE_TLS_CERT and NETSPLINE_TLS_KEY, or neither | As it says |
| not available from this network | **Allowed networks** in Settings only lets some networks in. See [locked out](server-settings#who-may-open-the-app) |
