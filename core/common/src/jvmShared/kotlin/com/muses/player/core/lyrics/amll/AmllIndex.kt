package com.muses.player.core.lyrics.amll

const val AMLL_INDEX_URL = "https://cdn.jsdelivr.net/gh/amll-dev/amll-ttml-db@main/metadata/raw-lyrics-index.jsonl"
const val AMLL_INDEX_TIMEOUT_SEC = 20L

class AmllIndexRepository(val loadFromNetwork: suspend () -> String)
