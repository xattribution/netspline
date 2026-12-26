package com.netspline.app.ui.account

import com.netspline.app.AppGraph
import com.netspline.app.core.LastManagerException
import com.netspline.app.data.Place

/**
 * Leaves the account, then stops what depended on it. [last]: the person knows no other
 * device can let one in. False, and still on the account, when that turns out to be so and they don't.
 */
suspend fun signOut(g: AppGraph, last: Boolean = false): Boolean {
    try {
        g.account.signOut(last)
    } catch (e: LastManagerException) {
        return false
    }
    g.db.pairQueries.all().executeAsList().filter { it.place.startsWith(Place.DEVICE) }.forEach { g.scheduler.cancel(it.id); g.db.pairQueries.remove(it.id) }
    g.scheduler.reschedule()
    return true
}
