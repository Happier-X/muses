package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"reflect"
	"strings"
)

// 客户端和桌面宿主从同一结构读写握手，避免同时维护两份字段名和回调地址。
func engineProtocol() string {
	var w strings.Builder
	fmt.Fprintf(&w, `package com.muses.player.engine

import com.muses.player.core.scrape.HostNotice
import kotlinx.serialization.json.*
import com.sun.net.httpserver.HttpExchange
import java.io.File
import java.net.*

internal object EngineProtocol {
    const val port = %d
    const val catalog = %q
    const val callbackPath = %q
    const val connectMs = %d
    const val readMs = %d
    const val limit = %d
    const val requestLimit = %d
    val address = Regex("[0-9]{1,5}:[a-f0-9]{%d}")
    fun handshakeFile(): File {
        val dir = System.getenv("LOCALAPPDATA")?.takeUnless(String::isBlank) ?: System.getProperty("user.home")
        return File(dir, "Muses/%s")
    }
    fun handshake(server: RpcServer, offset: Long) = buildJsonObject {
`, contract.EngineDevPort, contract.CatalogHeader, contract.CatalogPath, contract.CatalogConnectMillis, contract.CatalogReadMillis, contract.CatalogResponseLimit, contract.CatalogInputLimit, 2*contract.CatalogTokenBytes, contract.EngineFile)
	access := map[string]string{"Port": "server.port", "Token": "server.token", "PID": "ProcessHandle.current().pid()", "LogOffset": "offset", "Version": "EngineHost.version"}
	for f := range reflect.TypeFor[contract.EngineEndpoint]().Fields() {
		field := access[f.Name]
		if field == "" {
			panic(f.Name)
		}
		fmt.Fprintf(&w, "        put(%q, %s)\n", f.Tag.Get("json"), field)
	}
	w.WriteString(`    }
    fun health() = buildJsonObject {
        put("ok", true)
        put("app", "muses-engine")
        put("version", EngineHost.version)
    }
    fun configure(connection: HttpURLConnection, size: Int, key: String) = with(connection) {
        require(size <= requestLimit) { HostNotice.CatalogSize.text }
        setFixedLengthStreamingMode(size)
`)
	for _, field := range []struct{ k, v string }{{"instanceFollowRedirects", "false"}, {"connectTimeout", "connectMs"}, {"readTimeout", "readMs"}, {"requestMethod", "\"POST\""}, {"doOutput", "true"}} {
		fmt.Fprintf(&w, "        %s = %s\n", field.k, field.v)
	}
	for _, header := range []struct{ k, v string }{{"Authorization", "\"Bearer \" + key"}, {"Content-Type", "\"application/json\""}} {
		fmt.Fprintf(&w, "        setRequestProperty(%q, %s)\n", header.k, header.v)
	}
	w.WriteString(`    }
}

internal fun HttpExchange.reply(status: Int, data: String) {
    val content = data.encodeToByteArray()
    responseHeaders.set("Content-Type", "application/json; charset=utf-8")
    sendResponseHeaders(status, content.size.toLong())
    responseBody.use { it.write(content) }
}
`)
	return w.String()
}
