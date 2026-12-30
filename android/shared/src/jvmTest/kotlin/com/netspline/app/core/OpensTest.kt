package com.netspline.app.core

import kotlin.test.Test
import kotlin.test.assertEquals

class OpensTest {
    @Test
    fun whereALinkOpens() {
        for ((u, o) in listOf(
            "http://127.0.0.1:47822/s/x" to Opens.DEVICE, "https://localhost/s/x" to Opens.DEVICE, "http://[::1]:80/s/x" to Opens.DEVICE,
            "http://192.168.1.4/s/x" to Opens.HOME, "http://172.20.0.2:8080/s/x" to Opens.HOME, "http://[fd00::4]/s/x" to Opens.HOME, "http://nas.local:8080/s/x" to Opens.HOME, "http://truenas:47823/s/x" to Opens.HOME,
            "http://100.101.102.103/s/x" to Opens.TAILNET,
            "http://172.40.0.2/s/x" to Opens.ANYWHERE, "https://10.example.com/s/x" to Opens.ANYWHERE, "https://nas.example.com/s/x" to Opens.ANYWHERE, "https://connect.example.com/l#127.0.0.1/x" to Opens.ANYWHERE, "" to Opens.ANYWHERE,
        )) assertEquals(o, whereItOpens(u), u)
        assertEquals(Opens.TAILNET, whereItOpens("https://nas.tail1234.ts.net/s/x", true))
    }
}
