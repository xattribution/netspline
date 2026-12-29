package com.netspline.app.media

import com.netspline.app.core.Entry
import com.netspline.app.data.PhoneFs
import com.netspline.app.data.PlaceFs
import com.netspline.app.data.ServerFs

/** What kinds of files there are to look at, by their endings. The device says no for what it can't do. */
object Kinds {
    private fun set(s: String) = s.split(' ', '\n').filter { it.isNotEmpty() }.toSet()

    private val raw = set("dng cr2 cr3 crw nef nrw arw srf sr2 orf rw2 raf pef srw 3fr erf kdc mos iiq raw rwl")
    /** Those the phone may read itself. */
    val plain = set("jpg jpeg jfif jpe png apng gif webp avif bmp ico heic heif hif")
    val photos = plain + raw + set("tif tiff jxl psd psb")
    val moving = set("gif apng webp avif")
    val films = set("mp4 m4v mov qt 3gp 3g2 mkv webm ts mts m2ts m2t avi divx flv f4v mpg mpeg vob wmv asf ogv")
    val sounds = set("mp3 m4a m4b aac wav aif aiff aifc flac ac3 eac3 ec3 ogg oga opus mka wma ape wv amr dts")
    /** What the device can take apart for the player: internal/media. */
    val reels = set("mp4 m4v mov qt 3gp 3g2 mkv mka webm ts m2ts mts m2t avi divx flv f4v m4a m4b aif aiff aifc ac3 eac3 ec3 wav")
    /** Of which a device makes small pictures: internal/picture. */
    private val pictured = photos + set("mp4 m4v mov qt 3gp 3g2 mkv webm ts m2ts mts m2t avi divx flv f4v mp3 m4a m4b flac aif aiff epub docx pptx xlsx odt ods odp pages numbers key cbz 3mf stl gcode bgcode")
    /** Models and the like, of which its picture is what there is to see. */
    private val stills = set("3mf stl gcode bgcode pages numbers key")
    private val papers = set("docx docm dotx odt rtf epub xlsx xlsm ods pptx ppsx odp zip cbz jar tar tgz tbz tbz2 txz 7z rar")
    private val texts = set("txt md markdown csv tsv log srt vtt ass ssa nfo diff patch env gitignore editorconfig properties cfg conf ini toml yaml yml json xml html htm sh py go rs js mjs tsx jsx kt kts java c h cpp hpp cs css scss sql r rb php pl lua swift m mm dart scala clj ex exs erl hs vue svelte astro tf proto graphql gradle rst adoc org ics vcf eml ps1 bat cmd vbs tex")
    /** These do something when they are opened. They are only ever downloaded. */
    private val programs = set("exe msi msix appx bat cmd com scr pif ps1 vbs wsf hta reg lnk url apk apks xapk apkm aab jar dex so sh run pkg dmg deb rpm appimage command mobileconfig")

    fun film(e: Entry) = !e.dir && (e.kind == "video" || e.ext in films && e.kind != "code" && e.kind != "doc")
    fun sound(e: Entry) = !e.dir && (e.kind == "audio" || e.ext in sounds)
    fun photo(e: Entry) = !e.dir && e.ext in photos
    fun program(e: Entry) = e.ext in programs
    private fun tar(e: Entry) = e.ext in setOf("gz", "bz2", "xz") && e.name.substringBeforeLast('.').lowercase().endsWith(".tar")

    /** Whether to ask for a small picture of it. Only devices make them of everything. */
    fun small(e: Entry, fs: PlaceFs): Boolean = when {
        e.dir || e.kind == "code" -> false
        fs is PhoneFs -> e.ext in plain || film(e)
        fs is ServerFs -> e.ext in pictured
        else -> e.ext in plain
    }

    /** How the app shows it: image, video, audio, pdf, text, page, still, or "" for what another app has to open. */
    fun show(e: Entry, fs: PlaceFs): String = when {
        e.dir -> ""
        e.ext in plain -> "image"
        photo(e) -> if (fs is ServerFs) "image" else ""
        film(e) -> "video"
        sound(e) -> "audio"
        e.ext == "pdf" -> "pdf"
        e.ext == "svg" -> "page"
        e.ext in papers || tar(e) -> if (fs is ServerFs) "page" else ""
        e.ext in stills -> if (fs is ServerFs) "still" else ""
        e.ext in texts || e.kind == "code" || e.ext.isEmpty() && e.size > 0 -> "text"
        else -> ""
    }
}
