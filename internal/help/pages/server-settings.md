---
title: Settings of the self-hosted server
about: Where to find what under Settings, and every line you can add to the container's settings.
for: server
words: server settings, environment variables, container settings, compose, public address, home address, lan address, public port, folders, hidden names, exclude files, default expiry, upload limit, admin access, allowed networks, locked out, rescan, NETSPLINE_TRUSTED_PROXIES, NETSPLINE_LAN_URL
related: server, server-app, server-connect, server-users, ai-access
---

Nearly everything is under **Settings** in the browser, and [{app} on your own server](server-app#the-server-itself) explains it page by page. Most of it is for admins only. Everyone has **Signing in**, **Appearance**, **Notifications** and **AIs**.

## Addresses

- **Address for links and for everyone outside** is what share links and QR codes begin with.
- **Addresses at home and in a VPN** has the home address of the server. It is where devices look for the server on your own network, such as `https://192.168.1.20:47823`. There is room for eight, one on each line, and devices try all of them. So a NAS can have its home address and the one in Tailscale. If it's empty, the addresses you used at home count, as long as {app} answers there.
- The address your devices sign in at comes from [one line in the container's settings](server-connect#turn-it-on).

## The public port

Port 47824 serves the links for other people. Under **Also open from outside**, two more things can be turned on:

- **This app under every address**, and with it scripts with a key. Leave it off if you don't need it. Under the address for your devices the app is always there.
- **AI keys**, for an AI that runs outside your home.

## Folders

- **On this server** are the top folders inside `/data`. Only what is on can be found, opened or shared.
- **Names to leave out everywhere, one on each line** are skipped. `*` and `?` stand for any letters. These hidden names count for all folders.
- **From another NAS** adds [folders of other machines](server-nas).

**Storage and index** has **Scan now**, if a change from outside doesn't show up.

## Links

**New links** has when new links end, and the largest file people can send, in MB. An empty field means no limit.

## Who may open the app

**Allowed networks** takes addresses or ranges such as `192.168.1.0/24`. Then only they can open the app in the browser, also under the address for your devices. That means approving a device in the browser only works from there too. Links and devices that are signed in go on working from everywhere.

**Locked out?** Stop the container, delete the entry `admin_cidrs` from the table `settings` in `netspline.db` (or `burrow.db`, on a server from version 0.1.4 or earlier) with any SQLite program, and start it again.

## Scripts and AI

**AIs** has the keys that let an AI or a script work with your files. Choose the folders and what it may do there. With [devices](server-connect), a key can also read folders on your computers. The [tools](ai-tools) are the same as in {app}.

## Settings of the container

These go under `environment:`. Start the container again after a change. Lines that start with `BURROW_`, as they all did until version 0.1.4, go on working. If both are there, the new one counts.

| Line | What it does | If it's missing |
|---|---|---|
| `NETSPLINE_SERVE_CONNECT` | The address at which this is also [the server for your devices](server-connect) | off |
| `NETSPLINE_TRUSTED_PROXIES` | Addresses of your reverse proxy, separated by commas | only this machine |
| `NETSPLINE_SEND_PROGRAMS` | A folder with the sending programs, for the page behind [a code](transfers) | none |
| `NETSPLINE_NAME` | What other devices call this one | the name in **Devices**, or the machine's |
| `NETSPLINE_TAILSCALE_KEY` | Connects the server to [your Tailscale network](tailscale#without-a-click) by itself | empty |
| `NETSPLINE_LAN_URL` | The home address, in place of the one in Settings. Several with a space in between | empty |
| `NETSPLINE_SCAN_HOURS` | Hours between two full scans | `6` |
| `NETSPLINE_WATCH` | `false` turns off noticing changes at once | on |
| `NETSPLINE_ADDR` | The port with everything | `:47823` |
| `NETSPLINE_PUBLIC_ADDR` | The public port. `off` closes it | `:47824` |
| `NETSPLINE_DATA` | Where your files are inside the container | `/data` |
| `NETSPLINE_DROP` | Where uploads through links go | `/drop` |
| `NETSPLINE_STATE` | Where {app} keeps what it knows | `/state` |
| `NETSPLINE_TLS_CERT` | A file with your own certificate | it makes one |
| `NETSPLINE_TLS_KEY` | The key to it | |
| `NETSPLINE_TLS_PQ_ONLY` | `true` refuses browsers without post-quantum keys | off |
| `NETSPLINE_JOIN` | A [join code](add-nas), to be a device on another server's account | |
| `NETSPLINE_TETHER_PORT` | A fixed UDP port that you can forward, for phones that are paired without an account | any |
| `NETSPLINE_TETHER_BIN` | Where the helper program for it is | found by itself |

Four more are for people who work on the program: `NETSPLINE_TETHER_LOCAL` and `NETSPLINE_TETHER_LOG` for that helper, `NETSPLINE_ACME_URL` for another certificate authority, and `NETSPLINE_DRIVE_TRACE`, which writes down what the drive on Windows does.

## If something goes wrong

| Message | What to do |
|---|---|
| public address: use the form https://share.example.com | Nothing after the name, except a port |
| at most 8 addresses | Take some out of **Addresses at home and in a VPN**. Devices try no more |
| NETSPLINE_LAN_URL must look like https://192.168.1.20:47823 | Correct the line. The port belongs to it |
| give the device a name | Type one |
| only admins can do that | Ask an admin |
| not available from this network | **Allowed networks** doesn't include your network. See above |
| reach from anywhere is off on this server | This and the next ones are about phones that are paired without an account. Turn on **Paired phones without a port forward** under **Direct connections** |
| the bridge is starting; try again in a minute | As it says |
| the bridge didn't answer | Turn it off and on. The log has the reason |
| the bridge made no invite | The same |
| the bridge stopped | The same. It starts again by itself |
