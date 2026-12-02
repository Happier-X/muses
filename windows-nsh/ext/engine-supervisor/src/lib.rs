//! 引擎进程的看护者：界面不直接知道引擎在哪，问这里。
//!
//! - 引擎（`:engine-host`，无界面 JVM 进程）启动后把「端口 + token + pid」写进
//!   `%LOCALAPPDATA%\Muses\engine.json`，退出时删掉；
//! - `ensure()` 先看握手文件里的端口连不连得上，通就直接复用（开发态手动起的引擎也认），
//!   否则按 `MUSES_ENGINE_EXE` → `<应用目录>/engine/MusesEngine/MusesEngine.exe` 找可执行文件拉起来，
//!   等到握手文件出现且端口通为止；
//! - Windows 通过 Job Object 管理自行启动的引擎，界面进程退出时由系统回收引擎进程树。

use nsh_core::prelude::*;
#[cfg(not(windows))]
use std::process::Command;
use std::{
    fs,
    net::{SocketAddr, TcpStream},
    path::PathBuf,
    thread,
    time::{Duration, Instant},
};

#[cfg(windows)]
mod windows_job;

#[native_module("engine-supervisor")]
fn native(registry: &mut Registry) {
    registry.module::<Engine>();
}

/// 引擎进程的看护者，从 TSX 用 `Engine.ensure()` 调。
#[module]
pub struct Engine;

#[module]
impl Engine {
    /// 保证引擎在跑，返回 `{"port":47821,"token":"…","spawned":true}`。
    pub async fn ensure() -> Result<String, String> {
        blocking(probe_or_spawn).await.map_err(|e| e.to_string())?
    }

    /// 停掉引擎（连同进程树），返回一行结果说明。
    pub async fn stop() -> Result<String, String> {
        blocking(kill_engine).await.map_err(|e| e.to_string())?
    }
}

fn handshake_path() -> PathBuf {
    let base = std::env::var("LOCALAPPDATA").unwrap_or_default();
    PathBuf::from(base).join("Muses").join("engine.json")
}

/// 从握手文件里取一个字段，数字原样返回，字符串去掉引号。
fn field<'a>(json: &'a str, key: &str) -> Option<&'a str> {
    let after_key = &json[json.find(&format!("\"{key}\""))? + key.len() + 2..];
    let value = after_key[after_key.find(':')? + 1..].trim_start();
    match value.strip_prefix('"') {
        Some(rest) => Some(&rest[..rest.find('"')?]),
        None => Some(value[..value.find([',', '}']).unwrap_or(value.len())].trim()),
    }
}

/// 握手文件里的引擎还活着就返回它的端口与 token。
fn running() -> Option<(u16, String)> {
    let text = fs::read_to_string(handshake_path()).ok()?;
    let port: u16 = field(&text, "port")?.parse().ok()?;
    let token = field(&text, "token").unwrap_or_default().to_string();
    TcpStream::connect_timeout(&SocketAddr::from(([127, 0, 0, 1], port)), Duration::from_millis(400)).ok()?;
    Some((port, token))
}

fn probe_or_spawn() -> Result<String, String> {
    #[cfg(windows)]
    let mut job = windows_job::ENGINE_JOB.lock().unwrap();

    if let Some((port, token)) = running() {
        #[cfg(windows)]
        return Ok(endpoint(port, &token, job.is_some()));
        #[cfg(not(windows))]
        return Ok(endpoint(port, &token, false));
    }
    let exe = engine_exe().ok_or_else(|| {
        "找不到引擎可执行文件：检查 <应用目录>/engine/MusesEngine/，或设置 MUSES_ENGINE_EXE".to_string()
    })?;

    #[cfg(windows)]
    let started = windows_job::spawn(&exe)
        .map_err(|e| format!("启动引擎失败（{}）：{e}", exe.display()))?;

    #[cfg(not(windows))]
    {
        let mut command = Command::new(&exe);
        if let Some(dir) = exe.parent() {
            command.current_dir(dir);
        }
        command
            .spawn()
            .map_err(|e| format!("启动引擎失败（{}）：{e}", exe.display()))?;
    }

    let deadline = Instant::now() + Duration::from_secs(30);
    while Instant::now() < deadline {
        if let Some((port, token)) = running() {
            #[cfg(windows)]
            {
                *job = Some(started);
            }
            return Ok(endpoint(port, &token, true));
        }
        thread::sleep(Duration::from_millis(200));
    }
    Err("引擎启动超时（30 秒内没有写出握手文件）".to_string())
}

/// 从界面启动器所在目录向上查找随包携带的引擎。
fn engine_exe() -> Option<PathBuf> {
    if let Ok(explicit) = std::env::var("MUSES_ENGINE_EXE") {
        if !explicit.is_empty() {
            return Some(PathBuf::from(explicit));
        }
    }
    let exe = std::env::current_exe().ok()?;
    exe.ancestors()
        .map(|dir| dir.join("engine").join("MusesEngine").join(EXE_NAME))
        .find(|candidate| candidate.is_file())
}

#[cfg(windows)]
const EXE_NAME: &str = "MusesEngine.exe";
#[cfg(not(windows))]
const EXE_NAME: &str = "MusesEngine";

#[cfg(windows)]
fn kill_engine() -> Result<String, String> {
    windows_job::ENGINE_JOB.lock().unwrap().take();
    Ok("已释放引擎进程组".to_string())
}

#[cfg(not(windows))]
fn kill_engine() -> Result<String, String> {
    let text = fs::read_to_string(handshake_path()).map_err(|_| "引擎没有在跑".to_string())?;
    let pid = field(&text, "pid").ok_or("握手文件里没有 pid")?;
    let pid: u32 = pid.parse().map_err(|_| "握手文件里的 pid 不是数字")?;

    let status = Command::new("kill").args(["-9", &pid.to_string()]).status();

    status.map_err(|e| format!("结束引擎失败：{e}"))?;
    let _ = fs::remove_file(handshake_path());
    Ok(format!("已结束引擎进程 {pid}"))
}

fn endpoint(port: u16, token: &str, spawned: bool) -> String {
    let token = token.replace('\\', "\\\\").replace('"', "\\\"");
    format!("{{\"port\":{port},\"token\":\"{token}\",\"spawned\":{spawned}}}")
}
