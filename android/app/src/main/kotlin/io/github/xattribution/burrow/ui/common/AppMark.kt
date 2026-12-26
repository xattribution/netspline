package io.github.xattribution.burrow.ui.common

import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.colorResource
import androidx.compose.ui.res.painterResource
import io.github.xattribution.burrow.R

/** The app icon, drawn from its layers (an adaptive icon can't be painted directly). */
@Composable
fun AppMark(modifier: Modifier = Modifier) {
    Box(modifier.clip(RoundedCornerShape(22)).background(colorResource(R.color.icon_background)), contentAlignment = Alignment.Center) {
        Image(painterResource(R.drawable.ic_launcher_foreground), null, Modifier.fillMaxSize())
    }
}
