package com.jasonxu.bijou.tv.image

import android.content.Context
import coil3.ImageLoader
import coil3.disk.DiskCache
import coil3.memory.MemoryCache
import coil3.network.okhttp.OkHttpNetworkFetcherFactory
import coil3.request.crossfade
import com.jasonxu.bijou.tv.core.CoreClient
import okio.Path.Companion.toOkioPath

object CoverImages {
    /**
     * Coil loader for posters and covers. Requests go through [CoreClient.http], so `/api/v1/image`
     * calls carry the Bearer token.
     */
    fun loader(context: Context, client: CoreClient): ImageLoader {
        return ImageLoader.Builder(context)
            .components {
                add(OkHttpNetworkFetcherFactory(callFactory = { client.http }))
            }
            .memoryCache { MemoryCache.Builder().maxSizePercent(context, 0.15).build() }
            .diskCache {
                DiskCache.Builder()
                    .directory(context.cacheDir.resolve("covers").toOkioPath())
                    .maxSizeBytes(192L * 1024 * 1024)
                    .build()
            }
            .crossfade(true)
            .build()
    }
}
