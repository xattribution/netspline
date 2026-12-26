package com.netspline.app.core

import kotlinx.coroutines.CoroutineDispatcher

/** Where blocking network and file reads run. */
internal expect val ioDispatcher: CoroutineDispatcher
