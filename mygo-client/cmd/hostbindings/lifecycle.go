package main

import (
	"fmt"
	"muses/mygo-client/internal/contract"
	"strings"
)

func lifecycleBindings() string {
	var b strings.Builder
	fmt.Fprintf(&b, `private const val pluginId = %q
private const val settingsPath = %q
internal const val playerStatePath = %q
internal const val scriptLimit = %d
private val pendingSettings = java.util.concurrent.atomic.AtomicBoolean()

// 外部 Intent 只转发已知动作，不向宿主传递调试参数。
class MusesLauncher : android.app.Activity() {
    override fun onCreate(state: android.os.Bundle?) {
        super.onCreate(state)
        startActivity(Intent(this, MyGoActivity::class.java).apply {
            action = intent?.action?.takeIf { it == OPEN_SETTINGS_ACTION }
        })
        finish()
    }
}

internal fun registerPlugins() {
    PluginHost.register(pluginId, MusesPlugin())
    PluginHost.onIntent = { incoming ->
        PluginHost.activity?.window?.isNavigationBarContrastEnforced = false
        if (incoming.action == OPEN_SETTINGS_ACTION) {
            incoming.action = null
            pendingSettings.set(true)
            PluginHost.emit(pluginId, "openPlaybackSettings")
        }
    }
}

private val permissionLock = kotlinx.coroutines.sync.Mutex()

// 即使协程尚未启动就被取消，或发送回复时宿主恰好销毁，也只回复一次。
internal fun CoroutineScope.replyToPlugin(
    reply: PluginReply,
    interruption: () -> HostNotice,
    route: suspend () -> Any
): Job {
    val answered = java.util.concurrent.atomic.AtomicBoolean()
    val job = launch {
        try {
            val result = route()
            withContext(Dispatchers.Default) {
                val payload = if (result is JsonObject) JSONObject(result.toString()) else result
                if (answered.compareAndSet(false, true)) reply.success(payload)
            }
        } catch (cancelled: CancellationException) {
            throw cancelled
        } catch (failure: Exception) {
            if (answered.compareAndSet(false, true))
                reply.failure(PluginFailure("Muses", HostNotice.Request.detail(failure)))
        }
    }
    job.invokeOnCompletion { cause ->
        if (cause is CancellationException && answered.compareAndSet(false, true))
            reply.failure(PluginFailure("Inactive", interruption().text))
    }
    return job
}
`, contract.PluginID, contract.SettingsPath, contract.StatePath, contract.ScriptByteLimit)
	for _, g := range contract.PermissionGroups {
		fmt.Fprintf(&b, `internal suspend fun MyGoActivity.request%s() = permissionLock.withLock {
    val pending = MusicPermissions.run { %s }.filterNot {
        checkSelfPermission(it) == android.content.pm.PackageManager.PERMISSION_GRANTED
    }
    val grants = if (pending.isEmpty()) emptyMap() else
        awaitResult(ActivityResultContracts.RequestMultiplePermissions(), pending.toTypedArray())
`, g.Name, g.Permissions)
		if g.Required {
			b.WriteString("    pending.all { grants[it] == true }\n")
		} else {
			b.WriteString("    Unit\n")
		}
		b.WriteString("}\n")
	}
	return b.String()
}
func activityBindings() string {
	var flows, keys []string
	for i, f := range contract.LyricsOptions {
		flows = append(flows, "settings."+f.Property)
		keys = append(keys, fmt.Sprintf(".put(%q, values[%d])", f.Key, i))
	}
	return fmt.Sprintf(`
    private var startup: Job? = null
    private var resumed: Job? = null
    private var owner = java.lang.ref.WeakReference<MyGoActivity>(null)

    protected fun observeActivity(host: MyGoActivity) {
        if (owner.get() === host && resumed?.isActive == true) return
        startup?.cancel()
        startup = null
        resumed?.cancel()
        owner = java.lang.ref.WeakReference(host)
        resumed = host.lifecycleScope.launch {
            host.repeatOnLifecycle(Lifecycle.State.RESUMED) {
                player.connect()
                if (!Settings.canDrawOverlays(host) && settings.desktopLyricsEnabled.first())
                    settings.setDesktopLyricsEnabled(false)
                combine(listOf(%s)) { it.toList() }.distinctUntilChanged().collect { values ->
                    PluginHost.emit(pluginId, "desktopLyricsChanged", JSONObject()%s)
                }
            }
        }
    }

    private fun libraryReady(host: MyGoActivity) {
        observeActivity(host)
        if (startup != null) return
        startup = host.lifecycleScope.launch {
            supervisorScope {
                launch { getKoin().get<com.muses.player.core.lxsdk.store.BuiltinLxSourceUpdater>().runPeriodicChecks() }
                launch {
                    host.lifecycle.currentStateFlow.first { it.isAtLeast(Lifecycle.State.RESUMED) }
                    host.requestStartupPermissions()
                }
            }
        }
    }

    final override fun call(method: String, args: JSONObject, reply: PluginReply) {
        fun reject(why: HostNotice) = reply.failure(PluginFailure("Inactive", why.text))
        if (method == settingsPath) return reply.success(JSONObject().put("open", pendingSettings.getAndSet(false)))
        val activity = PluginHost.activity as? MyGoActivity ?: return reject(HostNotice.Inactive)
        if (method == playerStatePath && !activity.lifecycle.currentState.isAtLeast(Lifecycle.State.STARTED))
            return reject(HostNotice.Background)
        activity.lifecycleScope.replyToPlugin(reply, { interrupted(method, args) ?: HostNotice.Inactive }) {
            route(activity, method, args)
        }
    }
`, strings.Join(flows, ", "), strings.Join(keys, ""))
}
