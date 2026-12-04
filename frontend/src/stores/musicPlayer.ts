/**
 * 云栖阁 · LX 音乐播放器（共享状态）
 * 顶部播放器（原 MiniPlayer 位置）和音乐小组件卡片共用这一套状态与同一个音频元素，
 * 保证全站只有一处在放歌。播放地址只通过用户导入的音源脚本解析。
 */
import { ref, computed } from "vue";
import {
  fetchMusicConfig,
  fetchSources,
  startDownload,
  fetchDownloadTasks,
  fetchPlaylist,
  fetchPlaylistLyric,
  localStreamUrl,
  type MusicInfo,
  type DownloadTask,
  type PlaylistItem,
} from "@/utils/music";

export type PlayMode = "play" | "download" | "playDownload";
export type PanelTab = "search" | "playlist" | "downloads";

interface LyricLine {
  time: number;
  text: string;
}

const parseLrc = (text: string): LyricLine[] => {
  const lines: LyricLine[] = [];
  for (const raw of (text || "").split("\n")) {
    const m = raw.match(/\[(\d+):(\d+(?:\.\d+)?)\](.*)/);
    if (m) lines.push({ time: Number(m[1]) * 60 + Number(m[2]), text: m[3].trim() });
  }
  return lines.sort((a, b) => a.time - b.time);
};

// ---------- 单例状态 ----------
let audioEl: HTMLAudioElement | null = null;
const queue = ref<MusicInfo[]>([]);
const currentIndex = ref(-1);
const isPlaying = ref(false);
const currentTime = ref(0);
const duration = ref(0);
const resolving = ref(false);
const coverUrl = ref("");
const playError = ref("");
const mode = ref<PlayMode>("play");
const quality = ref("320k");
const lyricLines = ref<LyricLine[]>([]);
const panelOpen = ref(false);
const panelTab = ref<PanelTab>("search");
const engineOk = ref<boolean | null>(null);
const loadedSourceCount = ref(0);
const downloadTasks = ref<DownloadTask[]>([]);
const playlist = ref<PlaylistItem[]>([]);
const lyricsOpen = ref(false);
const notice = ref("");

const current = computed<MusicInfo | null>(() =>
  currentIndex.value >= 0 ? queue.value[currentIndex.value] : null
);
const volume = ref(
  Number(
    localStorage.getItem("yunqi-music-volume") ??
      localStorage.getItem("flat-nas-music-volume") ??
      0.8
  ) || 0.8
);
const autoPlayEnabled = ref(false);

const lyricIndex = computed(() => {
  let idx = -1;
  for (let i = 0; i < lyricLines.value.length; i++) {
    if (lyricLines.value[i].time <= currentTime.value) idx = i;
    else break;
  }
  return idx;
});
const currentLyric = computed(() =>
  lyricIndex.value >= 0 ? lyricLines.value[lyricIndex.value].text : ""
);
const modeLabel = computed(() =>
  mode.value === "play" ? "只播放" : mode.value === "download" ? "只下载" : "边播边下"
);
const progressPct = computed(() =>
  duration.value > 0 ? (currentTime.value / duration.value) * 100 : 0
);

let noticeTimer: ReturnType<typeof setTimeout> | null = null;
const showNotice = (msg: string) => {
  notice.value = msg;
  if (noticeTimer) clearTimeout(noticeTimer);
  noticeTimer = setTimeout(() => {
    if (notice.value === msg) notice.value = "";
  }, 3500);
};

const ensureAudio = (): HTMLAudioElement => {
  if (audioEl) return audioEl;
  audioEl = new Audio();
  audioEl.volume = volume.value;
  audioEl.addEventListener("timeupdate", () => {
    currentTime.value = audioEl?.currentTime || 0;
  });
  audioEl.addEventListener("loadedmetadata", () => {
    duration.value = audioEl?.duration || 0;
  });
  audioEl.addEventListener("play", () => {
    isPlaying.value = true;
  });
  audioEl.addEventListener("pause", () => {
    isPlaying.value = false;
  });
  audioEl.addEventListener("ended", () => {
    isPlaying.value = false;
    if (queue.value.length > 1) void step(1);
  });
  audioEl.addEventListener("error", () => {
    if (!audioEl?.src || !current.value) return;
    // 地址失效时自动补救：在线歌先重新取址一次，还不行就跳下一首，避免卡死报错
    const cur = current.value;
    if (cur.source !== "local" && playRetryCount < 1) {
      playRetryCount += 1;
      void playTrack(cur, undefined, true);
      return;
    }
    if (queue.value.length > 1 && playRetryCount < queue.value.length) {
      playRetryCount += 1;
      void step(1, true);
      return;
    }
    playError.value = "播放出错，这首歌的地址可能失效了";
    isPlaying.value = false;
  });
  return audioEl;
};

let playRetryCount = 0;

// ---------- 播放控制 ----------
const playTrack = async (info: MusicInfo, list?: MusicInfo[], isRetry = false) => {
  if (!isRetry) playRetryCount = 0;
  ensureAudio();
  if (list) {
    queue.value = list;
    currentIndex.value = list.findIndex(
      (x) => x.songmid === info.songmid && x.source === info.source
    );
  } else if (
    currentIndex.value < 0 ||
    queue.value[currentIndex.value]?.songmid !== info.songmid ||
    queue.value[currentIndex.value]?.source !== info.source
  ) {
    if (!queue.value.some((x) => x.songmid === info.songmid && x.source === info.source)) {
      queue.value = [info];
    }
    currentIndex.value = queue.value.findIndex(
      (x) => x.songmid === info.songmid && x.source === info.source
    );
  }
  playError.value = "";

  // 本地已下载歌曲：直接放 NAS 上的文件，不走音源解析、也不触发下载
  if (info.source === "local") {
    coverUrl.value = "";
    lyricLines.value = [];
    const a = ensureAudio();
    a.src = localStreamUrl(String(info.songmid));
    try {
      await a.play();
      isPlaying.value = true;
    } catch {
      playError.value = "播放失败，这首本地歌曲可能被删了";
      isPlaying.value = false;
    }
    fetchPlaylistLyric(String(info.songmid)).then((text) => {
      if (text && current.value?.songmid === info.songmid) {
        lyricLines.value = parseLrc(text);
      }
    });
    return;
  }

  // 只播放 NAS 已下载歌曲：在线歌曲先看歌单里有没有下好的，有就直接放本地文件；
  // 没有就先下载到 NAS，下完再放本地文件，不再在线直放。
  const norm = (s: string) =>
    (s || "").toLowerCase().replace(/[\s\-_·・'"'’‘“”《》<>[\]()（）]/g, "");
  const sameSong = (name: string, singer: string) =>
    norm(name) === norm(info.name) && norm(singer) === norm(info.singer);
  const findDownloaded = (list: PlaylistItem[]) =>
    list.find((it) => sameSong(it.name, it.singer));
  const playDownloaded = async (item: PlaylistItem) => {
    const q = playlistAsQueue(playlist.value);
    const localInfo = q.find((x) => x.songmid === item.id);
    if (localInfo) await playTrack(localInfo, q);
  };

  await refreshPlaylist();
  const hit = findDownloaded(playlist.value);
  if (hit) {
    await playDownloaded(hit);
    return;
  }

  // 没下过：先下载到 NAS（已有进行中的同名任务就不重复建）
  await refreshTasks();
  const existing = downloadTasks.value.find((x) => sameSong(x.name, x.singer));
  if (!existing || existing.status === "failed") {
    try {
      await startDownload(info.source, info, quality.value);
    } catch (e) {
      showNotice("下载启动失败：" + (e as Error).message);
      return;
    }
  }
  if (mode.value === "download") {
    showNotice(`已开始下载：${info.name}`);
    void refreshTasks();
    return;
  }
  showNotice(`还没下载到 NAS，正在下载，下完自动播放：${info.name}`);
  resolving.value = true;
  try {
    // 等这首歌的下载任务完成（最多等 5 分钟）
    const deadline = Date.now() + 5 * 60 * 1000;
    let done = false;
    let failed = "";
    while (Date.now() < deadline) {
      await new Promise((r) => setTimeout(r, 3000));
      await refreshTasks();
      const t = downloadTasks.value.find((x) => sameSong(x.name, x.singer));
      if (t?.status === "done") {
        done = true;
        break;
      }
      if (t?.status === "failed") {
        failed = t.error || "下载失败";
        break;
      }
    }
    if (!done) {
      playError.value = failed ? "下载失败：" + failed : "下载还没完成，去下载列表看看";
      isPlaying.value = false;
      return;
    }
    await refreshPlaylist();
    const item = findDownloaded(playlist.value);
    if (!item) {
      playError.value = "下载完成但歌单里没找到这首歌";
      isPlaying.value = false;
      return;
    }
    await playDownloaded(item);
  } finally {
    resolving.value = false;
  }
};

const togglePlay = async () => {
  const a = ensureAudio();
  if (!current.value) {
    panelOpen.value = true;
    panelTab.value = "search";
    return;
  }
  if (isPlaying.value) {
    a.pause();
  } else {
    if (!a.src) {
      await playTrack(current.value);
      return;
    }
    try {
      await a.play();
    } catch {
      playError.value = "播放失败，点下一首试试";
    }
  }
};

const step = async (dir: 1 | -1, auto = false) => {
  if (!queue.value.length) return;
  const idx =
    (currentIndex.value + dir + queue.value.length) % queue.value.length;
  await playTrack(queue.value[idx], undefined, auto);
};

const seekRatio = (ratio: number) => {
  const a = ensureAudio();
  if (!duration.value) return;
  a.currentTime = Math.max(0, Math.min(1, ratio)) * duration.value;
};

const setVolume = (v: number) => {
  const vol = Math.min(1, Math.max(0, v));
  volume.value = vol;
  localStorage.setItem("yunqi-music-volume", String(vol));
  // 设置页里旧播放器的音量滑杆用的是另一个 key，同步写过去保持一致
  localStorage.setItem("flat-nas-music-volume", String(vol));
  if (audioEl) audioEl.volume = vol;
};

const cycleMode = () => {
  mode.value =
    mode.value === "play" ? "playDownload" : mode.value === "playDownload" ? "download" : "play";
  showNotice("模式：" + modeLabel.value);
};

// ---------- 下载与歌单 ----------
const refreshTasks = async () => {
  try {
    downloadTasks.value = await fetchDownloadTasks();
  } catch {
    /* 忽略 */
  }
  void refreshPlaylist();
};

const refreshPlaylist = async () => {
  try {
    playlist.value = await fetchPlaylist();
  } catch {
    /* 忽略 */
  }
};

/** 把歌单条目转成播放队列用的歌曲对象 */
const playlistAsQueue = (list: PlaylistItem[]): MusicInfo[] =>
  list.map((it) => ({
    name: it.name,
    singer: it.singer,
    source: "local",
    songmid: it.id,
    albumName: "已下载",
    types: [],
  }));

const playPlaylistItem = (item: PlaylistItem) => {
  const q = playlistAsQueue(playlist.value);
  const info = q.find((x) => x.songmid === item.id) || q[0];
  if (info) void playTrack(info, q);
};

const seekToTime = (sec: number) => {
  const a = ensureAudio();
  a.currentTime = Math.max(0, sec);
};

const downloadTrack = async (info: MusicInfo) => {
  try {
    await startDownload(info.source, info, quality.value);
    showNotice(`已开始下载：${info.name}`);
    void refreshTasks();
  } catch (e) {
    showNotice("下载启动失败：" + (e as Error).message);
  }
};

// ---------- 初始化 ----------
let inited = false;

// 打开网页自动播放：放 NAS 上已下载的歌（本地歌单第一首起）。
// 浏览器不允许无交互自动出声时，先把歌载好，等用户首次点击/按键后自动开始。
const tryAutoPlay = async () => {
  if (!autoPlayEnabled.value || isPlaying.value || current.value) return;
  await refreshPlaylist();
  if (!playlist.value.length) return;
  const q = playlistAsQueue(playlist.value);
  queue.value = q;
  currentIndex.value = 0;
  const a = ensureAudio();
  a.src = localStreamUrl(String(q[0].songmid));
  try {
    await a.play();
    isPlaying.value = true;
  } catch {
    const startOnInteract = () => {
      window.removeEventListener("pointerdown", startOnInteract);
      window.removeEventListener("keydown", startOnInteract);
      if (!isPlaying.value && current.value) {
        void a.play().then(() => {
          isPlaying.value = true;
        }).catch(() => {
          /* 还是被拦就等用户手动点播放 */
        });
      }
    };
    window.addEventListener("pointerdown", startOnInteract);
    window.addEventListener("keydown", startOnInteract);
  }
};

const initPlayer = async () => {
  ensureAudio();
  if (inited) return;
  inited = true;
  try {
    const cfg = await fetchMusicConfig();
    if (cfg.defaultQuality) quality.value = cfg.defaultQuality;
    if (
      cfg.defaultMode === "download" ||
      cfg.defaultMode === "playDownload" ||
      cfg.defaultMode === "play"
    ) {
      mode.value = cfg.defaultMode;
    }
    autoPlayEnabled.value = !!cfg.autoPlay;
  } catch {
    /* 用默认值 */
  }
  try {
    const list = await fetchSources();
    loadedSourceCount.value = list.filter((s) => s.ok).length;
    engineOk.value = true;
  } catch {
    engineOk.value = false;
  }
  void refreshTasks();
  void tryAutoPlay();
};

const openPanel = (tab?: PanelTab) => {
  // 不指定页时：歌单里有歌就先看歌单，否则去搜索
  panelTab.value = tab ?? (playlist.value.length ? "playlist" : "search");
  panelOpen.value = true;
  void refreshPlaylist();
};

export function useMusicPlayer() {
  return {
    queue,
    currentIndex,
    current,
    isPlaying,
    currentTime,
    duration,
    volume,
    resolving,
    coverUrl,
    playError,
    mode,
    quality,
    lyricLines,
    currentLyric,
    panelOpen,
    panelTab,
    engineOk,
    autoPlayEnabled,
    loadedSourceCount,
    downloadTasks,
    playlist,
    lyricsOpen,
    lyricIndex,
    notice,
    modeLabel,
    progressPct,
    playTrack,
    togglePlay,
    step,
    seekRatio,
    seekToTime,
    setVolume,
    cycleMode,
    refreshTasks,
    refreshPlaylist,
    playPlaylistItem,
    downloadTrack,
    initPlayer,
    openPanel,
    showNotice,
  };
}
