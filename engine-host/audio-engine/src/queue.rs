use std::hash::{BuildHasher, RandomState};

#[derive(Clone, Copy, Debug, Default, PartialEq, Eq, serde::Deserialize)]
#[serde(rename_all = "lowercase")]
pub enum Repeat {
    #[default]
    All,
    One,
}

impl Repeat {
    pub fn name(self) -> &'static str {
        match self {
            Self::All => "all",
            Self::One => "one",
        }
    }
}

#[derive(Default)]
pub struct Queue {
    songs: Vec<String>,
    order: Vec<usize>,
    pub current: Option<usize>,
    pub shuffle: bool,
    pub repeat: Repeat,
}

pub enum Removal {
    KeepPlaying,
    PlayAt(usize),
    Stop,
}

impl Queue {
    pub fn replace(&mut self, songs: Vec<String>, id: &str) -> Result<usize, &'static str> {
        let original = songs
            .iter()
            .position(|song| song == id)
            .ok_or("曲目不在队列中")?;
        self.songs = songs;
        self.reorder(Some(original));
        self.current.ok_or("曲目不在队列中")
    }

    pub fn ids(&self) -> impl Iterator<Item = &str> {
        self.order.iter().map(|&index| self.songs[index].as_str())
    }

    pub fn id_at(&self, index: usize) -> Option<&str> {
        self.order
            .get(index)
            .map(|&original| self.songs[original].as_str())
    }

    pub fn require_item(&self, index: usize, id: &str) -> Result<(), &'static str> {
        if self.id_at(index) == Some(id) {
            Ok(())
        } else {
            Err("播放队列已变化，请重新选择")
        }
    }

    pub fn set_shuffle(&mut self, enabled: bool) {
        if self.shuffle != enabled {
            let playing = self
                .current
                .and_then(|index| self.order.get(index))
                .copied();
            self.shuffle = enabled;
            self.reorder(playing);
        }
    }

    fn reorder(&mut self, playing: Option<usize>) {
        self.order = (0..self.songs.len()).collect();
        if self.shuffle {
            let random = RandomState::new();
            self.order
                .sort_unstable_by_key(|&index| random.hash_one(index));
        }
        self.current =
            playing.and_then(|track| self.order.iter().position(|&index| index == track));
    }

    pub fn next(&self, automatic: bool) -> Option<usize> {
        let index = self.current?;
        if automatic && self.repeat == Repeat::One {
            return Some(index);
        }
        Some((index + 1) % self.order.len())
    }

    pub fn previous(&self) -> Option<usize> {
        self.current
            .map(|index| index.checked_sub(1).unwrap_or(self.order.len() - 1))
    }

    pub fn remove(&mut self, index: usize, id: &str) -> Result<Removal, &'static str> {
        self.require_item(index, id)?;
        let original = self.order.remove(index);
        self.songs.remove(original);
        for item in &mut self.order {
            if *item > original {
                *item -= 1;
            }
        }
        if self.order.is_empty() {
            self.current = None;
            return Ok(Removal::Stop);
        }
        match self.current {
            Some(current) if current == index => {
                let next = index % self.order.len();
                self.current = Some(next);
                Ok(Removal::PlayAt(next))
            }
            Some(current) if current > index => {
                self.current = Some(current - 1);
                Ok(Removal::KeepPlaying)
            }
            _ => Ok(Removal::KeepPlaying),
        }
    }

    pub fn clear(&mut self, expected: &[String]) -> Result<(), &'static str> {
        if !self.ids().eq(expected.iter().map(String::as_str)) {
            return Err("播放队列已变化，请重新确认");
        }
        self.songs.clear();
        self.order.clear();
        self.current = None;
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn letters() -> Vec<String> {
        ["a", "b", "c"].map(String::from).to_vec()
    }

    #[test]
    fn shuffle_and_removal_keep_current_and_restore_order() {
        let mut queue = Queue::default();
        assert_eq!(queue.replace(letters(), "b"), Ok(1));
        queue.set_shuffle(true);
        let index = queue.ids().position(|id| id == "a").unwrap();
        assert!(matches!(queue.remove(index, "a"), Ok(Removal::KeepPlaying)));
        assert_eq!(queue.id_at(queue.current.unwrap()), Some("b"));
        queue.set_shuffle(false);
        assert_eq!(queue.ids().collect::<Vec<_>>(), ["b", "c"]);
        assert_eq!(queue.current, Some(0));
        assert!(queue.remove(1, "b").is_err());
    }

    #[test]
    fn repeat_one_applies_at_track_end_and_clear_checks_snapshot() {
        let mut queue = Queue::default();
        queue.replace(letters(), "c").unwrap();
        assert_eq!(queue.next(true), Some(0));
        queue.repeat = Repeat::One;
        assert_eq!(queue.next(true), Some(2));
        assert_eq!(queue.next(false), Some(0));
        assert!(queue.clear(&[]).is_err());
        assert!(matches!(queue.remove(2, "c"), Ok(Removal::PlayAt(0))));
        let remaining = queue.ids().map(String::from).collect::<Vec<_>>();
        assert!(queue.clear(&remaining).is_ok());
        assert_eq!(queue.next(true), None);
        assert_eq!(queue.ids().count(), 0);
    }
}
