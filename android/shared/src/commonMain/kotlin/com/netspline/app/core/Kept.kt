package com.netspline.app.core

import com.netspline.app.core.db.Pair
import com.netspline.app.core.db.Transfer

/**
 * What still has the name this app had before Netspline. All of it is agreed on with somebody:
 * the servers and devices on the other side, files that are in people's folders already, or a
 * database that a phone has. A new name here would lock them out, so none of these change.
 */
internal object Kept {
    /** Part of every key of the channel to a server or device. Both sides have to put in the same. */
    const val CHANNEL = "burrow-v1"

    /** The same for the account: its keys, signatures and codes. */
    const val ACCOUNT = "burrow-account-v1 "

    /** The kind of Authorization header a Connect server looks for. */
    const val AUTHORIZATION = "Burrow"

    /** Hidden files that apps and servers from before leave in folders. */
    const val FILES = ".burrow-"

    /** How a file was called while it was downloaded. */
    const val DOWNLOADING = "${FILES}dl-"
}

/** How the link in a server's pairing code starts. Every server writes it so. */
const val PAIRING_LINK = "burrow://pair"

// The column keeps its name: SQLite can rename one from 3.25 on, and Android 10 has 3.22.
/** Which server 'home' was when the pair was made; empty: the one paired now. */
val Pair.server get() = burrow

/** Which server 'home' was when this was queued. */
val Transfer.server get() = burrow
