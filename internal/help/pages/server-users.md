---
title: People and two-factor sign-in
about: Give everyone a username of their own on your server, decide which folders they may open, set a new password for someone, and turn on two-factor sign-in.
for: server
words: add user, family, wife, kids, new user, permissions, folder access, grant, no access, read only user, admin, role, turn off account, disable user, delete user, server password, locked out, change password, two factor, totp, authenticator app, recovery codes, sign out everywhere, netspline reset-password, someone has my password
related: server-app, server-signin, server-devices, server-settings, password
---

Each person signs in with a username. They have their own links, favorites, keys for AIs and, if this is [the server for your devices](server-connect), their own computers. Nobody sees another person's devices, not even an admin.

## Add someone

1. Choose **Settings**, **People**, then **Add person**.
2. Type a **Username** and a **Password** with at least 10 characters. Tell them both. They can change the password. With Google or Apple set up, you can [send an invitation](server-app#people) in place of a password.
3. Choose **Add folder** and what they may do there.
4. Choose **Add person**.

   ![Add person, with a username, a password, Add folder and the button Add person](web-user)

Everyone starts as a **Member**, who sees the folders you give them. An **Admin** sees every folder and manages people and settings. Open the person to change the **Role**.

## Folder access

| Choice | What the person can do |
|---|---|
| **View** | Open and download |
| **View and share** | Also make links |
| **View and edit** | Also upload, rename, move and delete |
| **View, edit and share** | All of it |
| **No access** | Nothing. For a folder inside one they can see |

Each line counts for the folder and everything in it. If two fit, the more exact one wins. It works at once, also for their phones, links, AI and computers.

## Change your own password

Under **Settings**, **Signing in**, next to **Password**, choose **Change**. Type the current one and the new one. Other browsers are signed out. Your computers and phones stay signed in: remove one you don't trust under [Devices](server-devices#remove-a-device).

## When a password is lost or stolen

An admin can do this for anyone else:

1. Choose the person under **Settings**, **People**.
2. Next to **Password**, choose **Set a new one**.
3. Type it and choose **Set password**.

**This signs the person out everywhere.** Browsers, keys, paired phones and open codes end, and their computers and phones are taken off the account. So it's also what to do if someone else got the password or a device. They sign in again on each device and [approve it](server-devices). No files are touched.

**Forgot your own?** If the sign-in page has **Forgot password?**, [it mails you a link](server-signin#recovery-email).

**Nobody can sign in any more?** Run this on the NAS:

```
docker exec netspline netspline reset-password mara
```

On TrueNAS use `sudo docker exec $(sudo docker ps -qf name=netspline)` in front. It prints a new password for that username and does the same as above. It also turns off two-factor sign-in, and turns passwords on again if [they were off](server-signin#without-a-password). If no admin is left, add `--admin` at the end.

## Two-factor sign-in

After the password, signing in then also asks for a code from an app on your phone. Turn it on for every username that can sign in from the internet.

1. Choose **Settings**, **Signing in**, and next to **Authenticator app** choose **Set up**.
2. Scan the QR code with an authenticator app, such as Aegis, 1Password or Google Authenticator.
3. Type the **Code from the app**, and **Your password** if it asks for that.
4. Choose **Turn on**.

   ![Authenticator app, with the QR code, the field for the code, and Turn on](web-twofa)

5. Save the recovery codes. Each works once in place of a code, if you lose the phone.

**Lost the phone and the codes?** An admin chooses you under **People** and **Turn off** next to **Second step**.

## Turn someone off, or delete them

Open the person and turn off **Can sign in**. They are signed out, their links stop, and their devices can't connect. Everything comes back when you turn it on again.

**Remove** with their name ends their links for good and deletes their account and device list. Their files on the NAS and on their computers stay.

## What happens behind it

Passwords are kept as bcrypt hashes. Wrong tries are limited for each address and each username. A browser that signed in as you before, and your home network, have tries of their own, so strangers can't lock you out with wrong guesses.

A new password for someone puts a mark in the database. Until their devices are off the list, the server refuses all of them, so it doesn't matter how long that takes.

## If something goes wrong

| Message | What to do |
|---|---|
| wrong username or password | Capital letters count in the password. It doesn't say which of the two is wrong |
| password or code is wrong | Type both again. A code is good for about 30 seconds |
| that code is wrong or was already used | Wait for the next one. Each works once |
| that code didn't match; check the time on your phone and try the next code | The phone's clock has to be right. Set it to automatic |
| too many attempts; wait 15 minutes | As it says. Another browser you signed in with before may still work |
| too many attempts; wait a few minutes | The same |
| too many attempts for this account; wait an hour | The same. At home, port 47823 counts apart |
| too many codes tried; wait 15 minutes | The same, for two-factor codes |
| this account is turned off | An admin has to turn it on |
| this username is turned off | The same |
| This username is turned off on the NAS. | The same, said by {app}. The device stays on your account and connects again afterwards |
| The password was reset, so this device is being signed out. | Sign in again with the new password |
| current password is wrong | Type the one you sign in with now |
| password is wrong | The same |
| password must be at least 10 characters | Make it longer |
| password must be at most 72 characters | Make it shorter. Accented letters count twice |
| that username is taken | Choose another. Capital letters make no difference |
| username: 1-64 characters, no spaces, slashes, colons or @ | Leave them out |
| two-factor sign-in is already on | Reload the page |
| start setup first | Choose **Set up** again |
| Change your own password and two-factor sign-in under Settings. | For yourself it's under **Signing in** and not under **People** |
| An admin deletes this user on the NAS. | On this server an account can't be deleted from a device |
| keep at least one active admin | Make someone else an admin first |
| you can't delete yourself | Another admin has to |
| user not found | They were deleted. Reload the page |
| too many folder grants (200 max) | Give access to a folder further up |
| not a library folder: … | Check the spelling, and that the folder is on under **Settings**, **Folders** |
| admins only | Ask an admin |
| only an admin can do this | The same |
| not an IP address or range: … | For [Allowed networks](server-settings#who-may-open-the-app). Write `192.168.1.0/24` or one address |
| that list would lock out the network you're on now; include … | Add the address it names |
