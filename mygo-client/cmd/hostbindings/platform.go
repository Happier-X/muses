package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func renderPlatform() []byte {
	var permissions []string
	for _, permission := range []string{"READ_MEDIA_AUDIO", "POST_NOTIFICATIONS"} {
		permissions = append(permissions, "android.Manifest.permission."+permission)
	}
	var methods, cases, cancel strings.Builder
	for _, dep := range contract.AndroidServices {
		fmt.Fprintf(&methods, "    protected val %s: %s by inject()\n", dep.Field, dep.Class)
	}
	for _, op := range contract.InterruptedCalls {
		guard := ""
		if op.Setting != "" {
			guard = fmt.Sprintf(" && args.optString(\"key\") == %q", op.Setting)
		}
		fmt.Fprintf(&cancel, "            method == %q%s -> HostNotice.%s\n", op.Path, guard, op.Notice)
	}
	paths := map[string]bool{}
	for _, c := range contract.AndroidCalls {
		if paths[c.Path] {
			panic(c.Path)
		}
		paths[c.Path] = true
		params, args := []string{"host: MyGoActivity"}, []string{"host"}
		for _, arg := range strings.Fields(c.Params) {
			k, t, _ := strings.Cut(arg, ":")
			typ, expr := "String", fmt.Sprintf("args.getString(%q)", k)
			switch t {
			case "object":
				typ, expr = "JSONObject", "args"
			case "optional":
				expr = fmt.Sprintf("args.optString(%q)", k)
			case "":
			default:
				panic(arg)
			}
			params = append(params, k+": "+typ)
			args = append(args, expr)
		}
		call := c.Name + "(" + strings.Join(args, ", ") + ")"
		if c.IO {
			call = "withContext(Dispatchers.IO) { " + call + " }"
		}
		key, kind, _ := strings.Cut(c.Output, ":")
		typ := "String"
		switch key {
		case "object":
			typ = "JSONObject"
		case "raw":
		case "":
			typ = "Unit"
			call = "run { " + call + "; JSONObject() }"
		default:
			if kind == "int" {
				typ = "Int"
			}
			if strings.HasSuffix(key, "?") {
				typ += "?"
				key = strings.TrimSuffix(key, "?")
			}
			call = fmt.Sprintf("JSONObject().put(%q, %s)", key, call)
		}
		if c.Name != "libraryReady" {
			fmt.Fprintf(&methods, "    protected abstract suspend fun %s(%s): %s\n", c.Name, strings.Join(params, ", "), typ)
		}
		fmt.Fprintf(&cases, "        %q -> %s\n", c.Path, call)
	}
	return []byte(`package dev.mygo

import kotlinx.coroutines.*
import kotlinx.coroutines.flow.*
import androidx.lifecycle.*
import androidx.activity.result.contract.ActivityResultContracts
import android.provider.Settings
import android.content.Intent
import com.muses.player.OPEN_SETTINGS_ACTION
import kotlinx.coroutines.sync.withLock
import org.json.JSONObject
import org.koin.core.component.*
import com.muses.player.core.scrape.*
import com.muses.player.download.HostCommand
import kotlinx.serialization.json.*

` + lifecycleBindings() + `
internal object MusicPermissions {
    private val modern get() = android.os.Build.VERSION.SDK_INT >= android.os.Build.VERSION_CODES.TIRAMISU
    val startup get() = if (modern) listOf(` + strings.Join(permissions, ", ") + `) else emptyList()
    val library get() = if (modern) ` + permissions[0] + ` else android.Manifest.permission.READ_EXTERNAL_STORAGE
}

internal abstract class PlatformBridge : MyGoPlugin, KoinComponent {
` + activityBindings() + `
    private val routes by lazy { HostApi.Bridge.androidRoutes() }
    protected abstract suspend fun dispatch(host: MyGoActivity, cmd: HostCommand): JSONObject
    protected abstract suspend fun playback(method: String, args: JSONObject): JSONObject
    protected suspend fun route(host: MyGoActivity, method: String, args: JSONObject): Any = platformCall(host, method, args) ?: when {
        method in routes -> dispatch(host, withContext(Dispatchers.IO) {
            HostCommand(method, Json.parseToJsonElement(args.toString()).jsonObject)
        })
        else -> playback(method, args)
    }
    protected fun interrupted(method: String, args: JSONObject): HostNotice? =
        when {
` + cancel.String() + `            else -> null
        }
` + methods.String() + `
    protected suspend fun platformCall(host: MyGoActivity, method: String, args: JSONObject): Any? = when (method) {
` + cases.String() + `        else -> null
    }
}
`)
}
