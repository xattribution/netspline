---
title: Show the folders of another machine
about: Show a Windows share or a Synology, TrueNAS or Unraid folder next to the folders of your server.
for: server
words: connected nas, smb, samba, cifs, windows share, network share, unraid, second machine, mount share, another server, find shares, remote library
related: server-app, burrow-users, burrow-settings, add-nas
---

Your {server} can reach other machines at home and show their folders next to its own. Only admins can add one. If you want a NAS to be a **device** on your account, with {app}'s container on it, [do this instead](add-nas).

## Connect a share

1. Choose **Settings**, **Folders**. Under **From another NAS**, choose **Add a folder**.
2. Type a **Name**. Everyone sees it, and it can't be changed later.
3. Type the **Address**, and the **Username** and **Password** you use on that machine.
4. Type the name of the **Shared folder**, or choose **Find shared folders** and pick one.
5. Choose **Add**.

   ![Add a folder from another NAS, with its name, address, username, password and shared folder](web-remote)

It shows up under **Files**, next to the server's own folders. Admins see it at once. Give others [access](burrow-users#folder-access) as with any folder.

Under **More**, **Start in this folder of it** shows only a part of the share, such as `Projects/2026`. The port and the **Domain** are there too.

## Another {server}

A server that was connected with a key before goes on working, and is in the same list. New ones sign in as [a device](add-nas).

**Remove** next to a name ends the connection. No files are touched.

## What happens behind it

{server} speaks to the share itself. Your browser and your devices only talk to {server}. Passwords and keys are kept encrypted, with a key in the state folder, and are never shown again.

## Limits

- Search, links and downloads as .zip don't cover a connected NAS.
- Its folders aren't on your other devices as a drive with a fast index. They're read live, so they're as fast as the network in between.

## If something goes wrong

| Message | What to do |
|---|---|
| couldn't connect to …: … | Check the address, that the machine is on, and that SMB is turned on there |
| the NAS turned down that user name and password | Try them on a computer. Some need the **Domain** |
| couldn't open the share …: … | Check the name with **Find shared folders**, and that this user may open it |
| signed in, but couldn't list the shares: … | Type the name of the share yourself |
| enter the NAS's address, like 192.168.1.20 | Only the address, without `smb://` or slashes |
| enter the NAS's address | The same |
| enter the share's name, like Media | Only the name, without a folder |
| that port isn't valid | Leave the port empty for 445 |
| give it a name that works as a folder name | Leave out slashes and dots at the beginning |
| another connection already has that name | Choose another |
| a folder on this NAS already has that name | The same |
| a connection can't be renamed; remove it and add it again | As it says |
| connected, but couldn't list it: … | The user may not read that folder, or **Start in this folder of it** has a typo |
| could not add it: … | The reason stands behind it |
| could not read the stored connection | The file `remotes.key` in the state folder is gone or another one. Remove the connection and add it again |
| paste an API token made on that Burrow | Said to scripts that connect another server without a key |
| that Burrow didn't accept the token; make a new one there | It was deleted, or doesn't allow the REST API |
| that Burrow's certificate doesn't match the fingerprint | It has a new certificate, or something else answers there. Compare the fingerprint in its log |
| the certificate fingerprint should be 64 hex digits | Copy all of it |
| the other Burrow didn't answer a range request | It's a very old version. Update it |
| the connected NAS isn't answering | It's off or asleep |
| the connected NAS it was on is gone | The connection was removed, so this can't be restored here |
| no such connection | Someone removed it. Reload the page |
| folders on a connected NAS can't be downloaded as a zip yet | Download the files one by one, or copy the folder here first |
| those two folders are on different mounts; move it from the NAS instead | This is about two folders in your own library. Move it on the NAS itself |
