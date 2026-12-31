package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
)

// 大图只在 JVM 内部使用。除二进制字段外，与 Go 播放标签保持同一个字段集。
func renderTagSnapshot() string {
	var w strings.Builder
	w.WriteString(`package com.muses.player.core.scrape.ports

import com.muses.player.core.scrape.PlaybackTags

data class AudioFileSnapshot(val tags: TagPortTags, val coverKnown: Boolean)
data class TagPortTags(
`)
	t := reflect.TypeFor[contract.PlaybackTags]()
	var cmp, hash, projection []string
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		key := f.Tag.Get("json")
		typ, def := "String?", "null"
		match, code := key+" == other."+key, "("+key+"?.hashCode() ?: 0)"
		projection = append(projection, key+" = "+key)
		if key == "coverUri" {
			key = "cover"
			typ = "ByteArray?"
			match = "cover.contentEquals(other.cover)"
			code = "(cover?.contentHashCode() ?: 0)"
		}
		if f.Type.Kind() == reflect.Int64 {
			typ = "Long"
			def = "0L"
			code = key + ".hashCode()"
		}
		fmt.Fprintf(&w, "    val %s: %s = %s,\n", key, typ, def)
		cmp = append(cmp, match)
		hash = append(hash, code)
	}
	fmt.Fprintf(&w, `) {
    override fun equals(other: Any?) = this === other || other is TagPortTags &&
        %s
    override fun hashCode(): Int {
        var hash = %s
`, strings.Join(cmp, " &&\n        "), hash[0])
	for _, line := range hash[1:] {
		fmt.Fprintf(&w, "        hash = 31 * hash + %s\n", line)
	}
	return w.String() + "        return hash\n    }\n    fun playback(coverUri: String?) = PlaybackTags(" + strings.Join(projection, ", ") + ")\n}\n"
}

func renderArtwork() string {
	var w strings.Builder
	w.WriteString(`package com.muses.player.core.scrape.ports

import java.io.File
import org.jaudiotagger.audio.flac.metadatablock.MetadataBlockDataPicture
import org.jaudiotagger.tag.images.Artwork
import org.jaudiotagger.tag.FieldKey
import org.jaudiotagger.tag.Tag

internal class AndroidSafeArtwork(plan: TagPlan, bytes: ByteArray) : Artwork {
`)
	var copy strings.Builder
	for _, p := range []struct{ name, typ, init, property string }{
		{"BinaryData", "ByteArray?", "bytes", ""}, {"MimeType", "String?", "plan.mime", "mimeType"},
		{"Description", "String", "\"\"", "description"}, {"Width", "Int", "plan.width", "width"}, {"Height", "Int", "plan.height", "height"},
		{"Linked", "Boolean", "false", "isImageUrl"}, {"ImageUrl", "String", "\"\"", ""}, {"PictureType", "Int", "3", "pictureType"},
	} {
		key := "value" + p.name
		getter, param, def := "get", p.typ, ""
		if p.typ == "Boolean" {
			getter = "is"
		}
		if p.typ == "String" {
			param += "?"
			def = ".orEmpty()"
		}
		fmt.Fprintf(&w, "    private var %s: %s = %s\n    override fun %s%s() = %s\n    override fun set%s(value: %s) { %s = value%s }\n", key, p.typ, p.init, getter, p.name, key, p.name, param, key, def)
		if p.property != "" {
			fmt.Fprintf(&copy, "        %s = block.%s%s\n", key, p.property, def)
		}
	}
	w.WriteString(`    override fun setFromMetadataBlockDataPicture(block: MetadataBlockDataPicture) {
` + copy.String() + `        valueImageUrl = if (valueLinked) block.imageUrl.orEmpty() else ""
        valueBinaryData = if (valueLinked) null else block.imageData
    }
    override fun setFromFile(file: File): Unit = throw UnsupportedOperationException()
    override fun getImage(): Any = throw UnsupportedOperationException()
    override fun setImageFromData() = true
    fun setLinkedFromURL(url: String) { valueLinked = true; valueImageUrl = url }
}

internal fun Tag?.snapshot(duration: Long = 0, quality: String? = null) = TagPortTags(
`)
	for _, f := range contract.TagFields {
		fmt.Fprintf(&w, "    %s = this?.getFirst(FieldKey.%s),\n", f, strings.ToUpper(f))
	}
	return w.String() + `    cover = JaudiotaggerTagPort.readCoverSafely(this), durationMs = duration, audioQuality = quality,
)
`
}

func renderAudioHeader() string {
	var w strings.Builder
	w.WriteString(`package com.muses.player.core.media.scanner

import com.muses.player.core.scrape.HostApi
import java.io.File
import org.jaudiotagger.audio.AudioFileIO
import org.jaudiotagger.audio.AudioHeader

private inline fun <T> File.probe(extension: String? = null, read: (AudioHeader) -> T): T? = try {
    val audio = if (extension == null) AudioFileIO.read(this) else AudioFileIO.readAs(this, extension)
    read(audio.audioHeader)
} catch (e: Throwable) {
    if (e is kotlinx.coroutines.CancellationException || e is InterruptedException) throw e
    null
}
private fun AudioHeader.durationMillis() = trackLength.toLong().takeIf { it > 0 }?.times(1000)
fun audioDurationMs(file: File) = file.probe { it.durationMillis() }
fun inspectAudioHeader(file: File, extension: String? = null) = file.probe(extension) {
    DownloadInspection(it.durationMillis(), it.measureQuality())
} ?: DownloadInspection()

`)
	for i, fn := range []string{"fun AudioHeader?.qualityLabel() = this?.let", "private fun AudioHeader.measureQuality() = this.let"} {
		fmt.Fprintf(&w, "%s { header ->\n    HostApi.Media.%s(\n", fn, []string{"audioClassify", "audioMeasure"}[i])
		for _, p := range contract.AudioHeaderFields {
			if p.Key == "codec" && i == 0 {
				continue
			}
			fmt.Fprintf(&w, "        %s = runCatching { header.%s }.getOrDefault(%s),\n", p.Key, p.Getter, p.Default)
		}
		w.WriteString("    )\n}\n")
	}
	return w.String()
}
