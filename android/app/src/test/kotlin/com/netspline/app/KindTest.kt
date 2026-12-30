package com.netspline.app

import com.netspline.app.ui.net.Ic
import com.netspline.app.ui.net.kindWord
import org.junit.Assert.assertEquals
import org.junit.Assert.assertSame
import org.junit.Test

class KindTest {
    /** Its kind is that of an iPhone. One without a name is called "iPhone or iPad". */
    @Test
    fun anIpadIsKnownByItsName() {
        for (n in listOf("iPad", "Ann’s iPad Pro", "kitchen-ipad")) {
            assertEquals(n, "iPad", kindWord("ios", n))
            assertSame(n, Ic.tablet, Ic.device("ios", n))
        }
        for (n in listOf("", "iPhone", "Ann’s phone", "iPhone or iPad", "New iPhone or iPad")) {
            assertEquals(n, "iPhone or iPad", kindWord("ios", n))
            assertSame(n, Ic.phone, Ic.device("ios", n))
        }
        assertEquals("Mac", kindWord("mac", "Next to the iPad"))
        assertSame(Ic.laptop, Ic.device("mac", "Next to the iPad"))
    }
}
