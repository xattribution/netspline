package com.netspline.app.ui.common

import androidx.compose.material.icons.Icons
import androidx.compose.material.icons.filled.Folder
import androidx.compose.material.icons.outlined.Computer
import androidx.compose.material.icons.outlined.Devices
import androidx.compose.material.icons.outlined.Dns
import androidx.compose.material.icons.outlined.Folder
import androidx.compose.material.icons.outlined.FolderShared
import androidx.compose.material.icons.outlined.Lan
import androidx.compose.material.icons.outlined.LaptopMac
import androidx.compose.material.icons.outlined.PhoneAndroid
import androidx.compose.material.icons.outlined.PhoneIphone
import androidx.compose.material.icons.outlined.SdCard
import androidx.compose.material.icons.outlined.Storage
import androidx.compose.material.icons.outlined.TabletMac
import androidx.compose.material.icons.outlined.Usb
import androidx.compose.ui.graphics.vector.ImageVector
import com.netspline.app.core.isIpad
import com.netspline.app.data.Place

fun deviceIcon(kind: String, name: String = ""): ImageVector = if (isIpad(kind, name)) Icons.Outlined.TabletMac else when (kind) {
    "mac" -> Icons.Outlined.LaptopMac
    "nas" -> Icons.Outlined.Dns
    "android" -> Icons.Outlined.PhoneAndroid
    "ios" -> Icons.Outlined.PhoneIphone
    else -> Icons.Outlined.Computer
}

fun placeIcon(p: Place) = when (p) {
    is Place.Smb -> Icons.Outlined.Lan
    is Place.Peer -> Icons.Outlined.Dns
    is Place.Phone -> if (!p.removable) Icons.Outlined.PhoneAndroid else if (p.name.contains("usb", ignoreCase = true)) Icons.Outlined.Usb else Icons.Outlined.SdCard
    is Place.Folder -> Icons.Outlined.FolderShared
    is Place.Device -> deviceIcon(p.device.kind, p.device.name)
    is Place.All -> Icons.Outlined.Devices
    else -> Icons.Outlined.Storage
}
