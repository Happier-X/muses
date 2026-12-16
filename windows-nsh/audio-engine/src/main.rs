#![cfg_attr(windows, windows_subsystem = "windows")]

use rodio::{Decoder, OutputStream, OutputStreamBuilder, Sink, Source};
use serde::Deserialize;
use serde_json::{Value, json};
use std::{
    fs::File,
    io::{self, BufRead, BufReader, Write},
    time::Duration,
};
use stream_download::{Settings, StreamDownload, storage::temp::TempStorageProvider};
use tokio::runtime::Runtime;

type Result<T> = std::result::Result<T, Box<dyn std::error::Error>>;

#[derive(Deserialize)]
#[serde(tag = "action", rename_all = "camelCase")]
enum Command {
    Play { id: String, queue: Vec<String> },
    PlayAt { id: String, index: usize },
    Toggle,
    Previous,
    Next,
    Seek { milliseconds: u64, id: Option<String> },
    Volume { value: u8 },
    State,
}

#[derive(Deserialize)]
#[serde(tag = "kind", rename_all = "lowercase")]
enum Location {
    File { path: String },
    Http { url: String },
}

#[derive(Deserialize)]
#[serde(rename_all = "camelCase")]
struct Track {
    location: Location,
    duration_ms: u64,
}

struct Player {
    endpoint: String,
    token: String,
    runtime: Runtime,
    client: reqwest::Client,
    output: Option<OutputStream>,
    sink: Option<Sink>,
    queue: Vec<String>,
    index: Option<usize>,
    duration_ms: u64,
    volume: u8,
    error: Option<String>,
}

impl Player {
    fn load(&mut self, index: usize) -> Result<()> {
        self.sink = None;
        self.index = Some(index);
        self.duration_ms = 0;
        let track = self.runtime.block_on(async {
            self.client
                .post(&self.endpoint)
                .bearer_auth(&self.token)
                .json(&json!({ "songId": self.queue[index] }))
                .send()
                .await?
                .error_for_status()?
                .json::<Track>()
                .await
        })?;
        if self.output.is_none() {
            self.output = Some(OutputStreamBuilder::open_default_stream()?);
        }
        let sink = Sink::connect_new(self.output.as_ref().unwrap().mixer());
        sink.set_volume(f32::from(self.volume) / 100.0);
        self.duration_ms = match track.location {
            Location::File { path } => {
                let decoder = Decoder::try_from(File::open(path)?)?;
                let duration = decoder.total_duration();
                sink.append(decoder);
                duration
            }
            Location::Http { url } => {
                let source = self.runtime.block_on(async {
                    StreamDownload::new_http(
                        url.parse()?,
                        TempStorageProvider::new(),
                        Settings::default(),
                    )
                    .await
                    .map_err(|error| -> Box<dyn std::error::Error> { Box::new(error) })
                })?;
                let decoder = Decoder::try_from(BufReader::new(source))?;
                let duration = decoder.total_duration();
                sink.append(decoder);
                duration
            }
        }
        .map(|duration| duration.as_millis() as u64)
        .unwrap_or(track.duration_ms);
        self.sink = Some(sink);
        Ok(())
    }

    fn dispatch(&mut self, command: Command) -> Result<()> {
        match command {
            Command::Play { id, queue } => {
                let index = queue
                    .iter()
                    .position(|item| item == &id)
                    .ok_or("曲目不在队列中")?;
                self.queue = queue;
                self.load(index)?;
            }
            Command::PlayAt { id, index } => {
                if self.queue.get(index) != Some(&id) {
                    return Err("播放队列已变化，请重新选择".into());
                }
                self.load(index)?;
            }
            Command::Toggle => {
                if let Some(sink) = self.sink.as_ref().filter(|sink| !sink.empty()) {
                    if sink.is_paused() {
                        sink.play();
                    } else {
                        sink.pause();
                    }
                } else if let Some(index) = self.index {
                    self.load(index)?;
                }
            }
            Command::Previous => {
                if let Some(index) = self.index.filter(|index| *index > 0) {
                    self.load(index - 1)?;
                }
            }
            Command::Next => {
                if let Some(index) = self.index.filter(|index| index + 1 < self.queue.len()) {
                    self.load(index + 1)?;
                }
            }
            Command::Seek { milliseconds, id } => {
                if id.as_ref().is_some_and(|id| {
                    self.index.and_then(|index| self.queue.get(index)) != Some(id)
                }) {
                    return Err("歌曲已切换，请重新调整进度".into());
                }
                let sink = self.sink.as_ref().ok_or("当前歌曲尚未就绪")?;
                let target = if self.duration_ms > 0 {
                    milliseconds.min(self.duration_ms)
                } else {
                    milliseconds
                };
                sink.try_seek(Duration::from_millis(target))?;
            }
            Command::Volume { value } => {
                self.volume = value.min(100);
                if let Some(sink) = &self.sink {
                    sink.set_volume(f32::from(self.volume) / 100.0);
                }
            }
            Command::State => {
                if self.sink.as_ref().is_some_and(Sink::empty)
                    && let Some(index) = self.index.filter(|index| index + 1 < self.queue.len())
                {
                    self.load(index + 1)?;
                }
            }
        }
        Ok(())
    }

    fn state(&self) -> Value {
        json!({
            "songId": self.index.map(|index| &self.queue[index]),
            "isPlaying": self.sink.as_ref().is_some_and(|sink| !sink.empty() && !sink.is_paused()),
            "positionMs": self.sink.as_ref().map_or(0, |sink| {
                if sink.empty() { self.duration_ms } else { sink.get_pos().as_millis() as u64 }
            }),
            "durationMs": self.duration_ms,
            "volume": self.volume,
            "status": "",
            "playbackError": self.error,
            "queue": self.queue,
            "queueIndex": self.index,
        })
    }
}

fn main() -> Result<()> {
    let mut args = std::env::args().skip(1);
    let mut player = Player {
        endpoint: args.next().ok_or("缺少音源服务地址")?,
        token: args.next().ok_or("缺少音源服务令牌")?,
        runtime: Runtime::new()?,
        client: reqwest::Client::builder()
            .timeout(Duration::from_secs(20))
            .build()?,
        output: None,
        sink: None,
        queue: Vec::new(),
        index: None,
        duration_ms: 0,
        volume: 100,
        error: None,
    };
    let mut stdout = io::stdout().lock();
    for line in io::stdin().lock().lines() {
        let command: Command = serde_json::from_str(&line?)?;
        if !matches!(command, Command::State) {
            player.error = None;
        }
        if let Err(error) = player.dispatch(command) {
            player.error = Some(error.to_string());
        }
        serde_json::to_writer(&mut stdout, &player.state())?;
        writeln!(stdout)?;
        stdout.flush()?;
    }
    Ok(())
}
