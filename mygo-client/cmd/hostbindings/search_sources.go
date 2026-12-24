package main

import (
	"bytes"
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func renderChains() string {
	var b strings.Builder
	b.WriteString(`package com.muses.player.core.scrape.editmeta

import com.muses.player.core.lyrics.amll.AmllTtmlDbClient
import com.muses.player.core.lyrics.http.LyricsHttp
import com.muses.player.core.lyrics.lrclib.LrclibProvider
import com.muses.player.core.lyrics.provider.PlatformLyricsProvider
import com.muses.player.core.model.scrape.OnlineTextSource
import com.muses.player.core.scrape.*
import com.muses.player.core.scrape.cover.*
import com.muses.player.core.scrape.gdstudio.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.scrape.international.*
import com.muses.player.core.scrape.text.TextMetaMatcher

class ScrapeChains(
    http: ScrapeHttp, lyrics: LyricsHttp, amll: AmllTtmlDbClient, lrc: LrclibProvider,
    gd: GdScrapeClient, mb: MusicBrainzClient, settings: LrcApiSettingsStore, profile: ScrapeProfile,
) {
`)
	for _, dim := range []string{"text", "cover", "lyrics"} {
		fmt.Fprintf(&b, "    private val %sPorts = profile.%s.flatMap { key ->\n        when (key) {\n", dim, dim)
		for _, p := range contract.Providers {
			if dim != p.Dimension {
				continue
			}
			factory := p.Factory + "(" + p.Client + ")"
			if p.Factory == "" {
				title := strings.ToUpper(dim[:1]) + dim[1:]
				factory = fmt.Sprintf("Go%sProvider(http, Online%sSource.%s)", title, title, p.Key)
			}
			call := "listOf(" + factory + ")"
			if p.Key == "PLATFORMS" {
				call = p.Factory + ".defaultChain(" + p.Client + ").map(::ProviderLyricsPort)"
			}
			fmt.Fprintf(&b, "            %q -> %s\n", p.Key, call)
		}
		b.WriteString("            else -> error(\"未知搜索来源 $key\")\n        }\n    }\n")
	}
	return b.String() + `    val textMatcher = TextMetaMatcher(textPorts)
    val coverMatcher = CoverMatcher(coverPorts)
    val search = EditCloudMetaSearch(textPorts, coverPorts, lyricsPorts, http::verifyImage)
}
`
}
func renderProviders(files map[string]*bytes.Buffer) {
	for _, p := range contract.Providers {
		if p.Client != "gd" && p.Client != "mb" && p.Key != "LRCAPI" {
			continue
		}
		pkg, service := "international", "MusicBrainzClient"
		if p.Client == "gd" {
			pkg, service = "gdstudio", "GdScrapeClient"
		}
		w := new(bytes.Buffer)
		files["provider."+p.Factory] = w
		fmt.Fprintf(w, `package com.muses.player.core.scrape.%s

import com.muses.player.core.scrape.*
import com.muses.player.core.scrape.text.*
import com.muses.player.core.scrape.cover.*
import com.muses.player.core.scrape.editmeta.*
import com.muses.player.core.scrape.http.ScrapeHttp
import com.muses.player.core.model.scrape.*

`, pkg)
		fields := "private val client: " + service
		if p.Key == "LRCAPI" {
			fields = "private val http: ScrapeHttp, private val baseUrl: suspend () -> String = { DEFAULT_LRC_API_URL }"
		}
		port := map[string]string{"text": "TextMetaProvider", "cover": "CoverProvider", "lyrics": "LyricsSearchPort"}[p.Dimension]
		fmt.Fprintf(w, "class %s(%s) : %s {\n", p.Factory, fields, port)
		if p.Dimension == "text" {
			fmt.Fprintf(w, `    override val id = OnlineTextSource.%s
    override suspend fun searchCandidates(query: OnlineTextQuery) = client.search(query.title, query.artist).hits
    override suspend fun search(query: OnlineTextQuery) = pickBestHit(searchCandidates(query), query)
}
`, p.Key)
			continue
		}
		cover := p.Dimension == "cover"
		if cover {
			fmt.Fprintf(w, `    override val id = OnlineCoverSource.%s
    override suspend fun searchCoverUrl(query: OnlineCoverQuery): String? {
`, p.Key)
		} else {
			id := "lrcapi"
			if p.Key == "GD" {
				id = "gdstudio"
			}
			fmt.Fprintf(w, `    override val id = %q
    override suspend fun searchLyrics(query: EditCloudMetaQuery): LyricsHit? {
`, id)
		}
		if p.Key == "LRCAPI" {
			fmt.Fprintf(w, "        val url = HostApi.Search.lrcUrl(baseUrl(), %t, query.title, query.artist, query.album) ?: return null\n", cover)
			if cover {
				w.WriteString("        return optionalResult { http.verifyImage(url); url }\n")
			} else {
				w.WriteString("        return optionalResult { http.getText(url) }?.let(HostApi.Search::lrcHit)\n")
			}
		} else {
			field, resolve := "lyrics", "client.lyrics(url)"
			if cover {
				field = "covers"
				resolve = "client.cover(url)"
			}
			if p.Client == "mb" {
				resolve = "optionalResult { client.cover(url, rows.headers) }"
			}
			fmt.Fprintf(w, `        if (query.artist.isNullOrBlank()) return null
        val rows = client.search(query.title, query.artist, query.album)
        for (url in rows.%s) %s?.let { return it }
        return null
`, field, resolve)
		}
		w.WriteString("    }\n}\n")
	}
}
