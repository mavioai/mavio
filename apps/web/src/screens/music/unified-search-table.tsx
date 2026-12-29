// P2 Cross-Platform Entity Aggregation for unified Music Search:
// Collapses matching local/cloud items and multi-platform streaming results
// (QQ Music / NetEase / YouTube Music) into one canonical track row with
// multi-source badges and an inline expandable source switcher.
import { durationMs } from "@bufbuild/protobuf/wkt";
import {
  artwork,
  formatTrackTime,
  type ServerEntry,
  sizedMusicCover,
  useArchiveOnlineMusic,
} from "@mavio/client-ts";
import { ImageKind, type Item } from "@mavio/proto/mavio/library/v1/item_pb";
import type { OnlineMusicTrack } from "@mavio/proto/mavio/music/v1/music_pb";
import { Link } from "@tanstack/react-router";
import { useMemo, useState } from "react";

import { t } from "../../i18n.ts";
import { Icon } from "../../icon.tsx";
import { isOnlineTrackId, onlineTrackId, useMusicPlayer } from "../../music/music-context.tsx";
import { usePrefs } from "../../prefs.ts";
import { Artwork } from "../../ui.tsx";

const TRAD_TO_SIMP: Record<string, string> = {
  臺: "台", 愛: "爱", 夢: "梦", 聽: "听", 說: "说", 雲: "云", 風: "风", 華: "华",
  國: "国", 樂: "乐", 戀: "恋", 時: "时", 開: "开", 門: "门", 書: "书", 長: "长",
  飛: "飞", 電: "电", 車: "车", 聲: "声", 動: "动", 無: "无", 與: "与", 為: "为",
  裡: "里", 裏: "里", 來: "来", 後: "后", 見: "见", 過: "过", 還: "还", 這: "这",
  個: "个", 們: "们", 從: "从", 當: "当", 發: "发", 髮: "发", 對: "对", 點: "点",
  會: "会", 讓: "让", 離: "离", 別: "别", 舊: "旧", 歲: "岁", 經: "经", 記: "记",
  憶: "忆", 藍: "蓝", 紅: "红", 葉: "叶", 陽: "阳", 陰: "阴", 魚: "鱼", 鳥: "鸟",
  龍: "龙", 鳳: "凤", 傑: "杰", 倫: "伦", 陳: "陈", 張: "张", 劉: "刘", 鄧: "邓",
  謝: "谢", 許: "许", 楊: "杨", 趙: "赵", 黃: "黄", 孫: "孙", 馬: "马", 羅: "罗",
  鄭: "郑", 韓: "韩", 馮: "冯", 蘇: "苏", 盧: "卢", 蔣: "蒋", 鐘: "钟", 譚: "谭",
  蕭: "萧", 韋: "韦", 範: "范", 齊: "齐", 魯: "鲁", 顏: "颜", 賴: "赖", 歡: "欢",
  淚: "泪", 傷: "伤", 寫: "写", 給: "给", 妳: "你", 誰: "谁", 總: "总", 關: "关",
  於: "于", 雙: "双", 萬: "万", 億: "亿", 變: "变", 難: "难", 遠: "远", 邊: "边",
  間: "间", 問: "问", 題: "题", 頭: "头", 臉: "脸", 錯: "错", 實: "实", 際: "际",
  樣: "样", 氣: "气", 體: "体", 親: "亲", 節: "节", 靜: "静", 輕: "轻", 響: "响",
  獨: "独", 誇: "夸", 轉: "转", 輝: "辉", 闊: "阔", 溫: "温", 曖: "暧", 強: "强",
  語: "语", 粵: "粤", 終: "终", 願: "愿", 櫻: "樱", 盡: "尽", 遲: "迟", 選: "选",
  擇: "择", 擁: "拥", 覺: "觉", 試: "试", 話: "话", 機: "机", 畫: "画", 詩: "诗",
  詞: "词", 團: "团", 場: "场", 錄: "录", 輯: "辑", 紀: "纪", 純: "纯", 鋼: "钢",
  線: "线", 結: "结", 緣: "缘", 燈: "灯", 煙: "烟", 號: "号", 碼: "码", 橋: "桥",
  隻: "只", 條: "条", 頁: "页", 層: "层", 樓: "楼", 閉: "闭", 鏡: "镜", 寬: "宽",
  淺: "浅", 涼: "凉", 熱: "热", 濕: "湿", 乾: "干", 滿: "满", 虛: "虚", 惡: "恶",
  醜: "丑", 癡: "痴", 瘋: "疯", 聰: "聪", 綠: "绿", 銀: "银", 鐵: "铁", 銅: "铜",
  鑽: "钻", 寶: "宝", 貝: "贝", 買: "买", 賣: "卖", 貴: "贵", 窮: "穷", 極: "极",
  頂: "顶", 側: "侧", 內: "内", 鄰: "邻", 鄉: "乡", 鎮: "镇", 縣: "县", 區: "区",
  島: "岛", 灣: "湾", 濱: "滨", 灘: "滩", 瀾: "澜", 濤: "涛", 湧: "涌", 滾: "滚",
  燒: "烧", 爛: "烂", 燦: "灿", 閃: "闪", 霧: "雾", 凍: "冻", 曆: "历", 針: "针",
  鍊: "链", 鎖: "锁", 鑰: "钥", 盤: "盘", 帶: "带", 網: "网", 絡: "络", 訊: "讯",
  傳: "传", 遞: "递", 棄: "弃", 駐: "驻", 躍: "跃", 趕: "赶", 隱: "隐", 顯: "显",
  現: "现", 視: "视", 觀: "观", 覽: "览", 聞: "闻", 講: "讲", 談: "谈", 論: "论",
  議: "议", 評: "评", 讚: "赞", 罵: "骂", 責: "责", 訴: "诉", 應: "应", 諾: "诺",
  請: "请", 換: "换", 決: "决", 斷: "断", 續: "续", 繼: "继", 載: "载", 運: "运",
  搖: "摇", 擺: "摆", 撫: "抚", 牽: "牵", 舉: "举", 揚: "扬", 揮: "挥", 讀: "读",
  唸: "念", 誦: "诵", 懷: "怀", 憐: "怜", 驗: "验", 練: "练", 習: "习", 學: "学",
  師: "师", 輩: "辈", 侶: "侣", 敵: "敌", 戰: "战", 爭: "争", 勝: "胜", 敗: "败",
  輸: "输", 贏: "赢", 榮: "荣", 譽: "誉", 恥: "耻", 罰: "罚", 賞: "赏", 獎: "奖",
  勵: "励", 奮: "奋", 鬥: "斗", 堅: "坚", 軟: "软", 剛: "刚", 順: "顺", 險: "险",
  複: "复", 雜: "杂", 簡: "简", 單: "单", 淒: "凄", 慘: "惨", 暢: "畅", 緩: "缓",
  閒: "闲", 懶: "懒", 憊: "惫", 甦: "苏", 壽: "寿", 滅: "灭", 喪: "丧", 靈: "灵",
  聖: "圣", 賢: "贤", 喬: "乔", 嚴: "严", 鄒: "邹", 顧: "顾", 錢: "钱", 賈: "贾",
};

function foldCjk(s: string): string {
  let out = "";
  for (const ch of s) out += TRAD_TO_SIMP[ch] ?? ch;
  return out;
}

function versionTag(title: string): string {
  const low = foldCjk(title).toLowerCase();
  if (/伴奏|纯音乐|instrumental|karaoke|off vocal/.test(low)) return "inst";
  if (/\(live|（live|\blive\b|现场|演唱会/.test(low)) return "live";
  if (/remix|混音/.test(low)) return "remix";
  if (/dj版|\bdj\b/.test(low)) return "dj";
  return "";
}

function normKey(s: string): string {
  let v = foldCjk(s).trim().toLowerCase();
  const idx = v.search(/[（([\u3010]/);
  if (idx > 0) v = v.slice(0, idx).trim();
  return v.replace(/[^\p{L}\p{N}]+/gu, " ").trim();
}

function firstArtist(s: string): string {
  const parts = s.split(/\s*(?:\/|,|、|&|feat\.|ft\.)\s*/i);
  return (parts[0] ?? s).trim();
}

export interface AggregatedTrack {
  key: string;
  title: string;
  artist: string;
  album: string;
  durationMs: number;
  coverUrl?: string;
  localItem?: Item;
  onlineTracks: OnlineMusicTrack[];
  primaryOnline?: OnlineMusicTrack;
}

export function UnifiedSearchTrackTable({
  server,
  localTracks,
  onlineTracks,
}: {
  server: ServerEntry;
  localTracks: Item[];
  onlineTracks: OnlineMusicTrack[];
}) {
  const player = useMusicPlayer();
  const musicPrefs = usePrefs().music;
  const archiveMut = useArchiveOnlineMusic(server);
  const [expandedKey, setExpandedKey] = useState<string | null>(null);
  const [archivedKeys, setArchivedKeys] = useState<Record<string, string>>({});

  const groups = useMemo<AggregatedTrack[]>(() => {
    const map = new Map<string, AggregatedTrack>();
    const order: AggregatedTrack[] = [];

    const keyFor = (title: string, artist: string) => {
      const nt = normKey(title);
      const na = normKey(firstArtist(artist));
      const vt = versionTag(title);
      return `${nt}|${na}|${vt}`;
    };

    for (const item of localTracks) {
      const artist = (item.artists.length ? item.artists : item.albumArtists).join(", ");
      const k = keyFor(item.name, artist);
      const existing = map.get(k);
      if (existing) {
        if (!existing.localItem) existing.localItem = item;
        continue;
      }
      const g: AggregatedTrack = {
        key: k || `local:${item.id}`,
        title: item.name,
        artist,
        album: item.albumName,
        durationMs: item.runtime ? durationMs(item.runtime) : 0,
        coverUrl: artwork(server, item, ImageKind.PRIMARY, 100)?.url,
        localItem: item,
        onlineTracks: [],
      };
      map.set(g.key, g);
      order.push(g);
    }

    for (const tr of onlineTracks) {
      const k = keyFor(tr.title, tr.artist);
      const existing = map.get(k);
      if (existing) {
        if (!existing.onlineTracks.some((x) => x.pluginId === tr.pluginId && x.externalId === tr.externalId)) {
          existing.onlineTracks.push(tr);
        }
        if (!existing.primaryOnline || (existing.primaryOnline.unavailable && !tr.unavailable)) {
          existing.primaryOnline = tr;
        }
        if (!existing.coverUrl && tr.coverUrl) existing.coverUrl = sizedMusicCover(tr.coverUrl, 100);
        if (!existing.album && tr.album) existing.album = tr.album;
        if (!existing.durationMs && tr.durationMs > 0n) existing.durationMs = Number(tr.durationMs);
        continue;
      }
      const g: AggregatedTrack = {
        key: k || `online:${tr.pluginId}:${tr.externalId}`,
        title: tr.title,
        artist: tr.artist,
        album: tr.album,
        durationMs: Number(tr.durationMs),
        coverUrl: sizedMusicCover(tr.coverUrl, 100),
        onlineTracks: [tr],
        primaryOnline: tr,
      };
      map.set(g.key, g);
      order.push(g);
    }
    return order;
  }, [localTracks, onlineTracks, server]);

  const mixedQueueEntries = useMemo(
    () =>
      groups.map((g) => {
        if (g.localItem && musicPrefs.sourcePriority !== "streaming_first") {
          return { item: g.localItem };
        }
        if (g.primaryOnline) return { onlineTrack: g.primaryOnline };
        return { item: g.localItem };
      }),
    [groups, musicPrefs.sourcePriority],
  );

  return (
    <div className="divide-y divide-border/50 overflow-hidden rounded-2xl border border-border/80 bg-surface">
      {groups.map((g, idx) => {
        const sourceCount = (g.localItem ? 1 : 0) + g.onlineTracks.length;
        const active =
          (!!g.localItem && player.current?.id === g.localItem.id) ||
          (isOnlineTrackId(player.current?.id) &&
            g.onlineTracks.some((tr) => onlineTrackId(tr) === player.current?.id));
        const expanded = expandedKey === g.key;
        const primary = g.primaryOnline;
        const archivedMsg = archivedKeys[g.key];

        return (
          <div key={g.key} className="flex flex-col">
            <div
              className={`group flex items-center gap-3 px-3.5 py-2.5 transition-colors hover:bg-fill/65 ${
                active ? "bg-fill-selected/70" : ""
              }`}
            >
              <button
                type="button"
                onClick={() => player.playMixedTracks(server, mixedQueueEntries, idx)}
                className="relative size-11 shrink-0 overflow-hidden rounded-lg bg-fill"
                aria-label={t("player.play")}
              >
                <Artwork src={g.coverUrl} alt={g.title} icon="music" className="size-11 rounded-lg" />
                <span
                  className={`absolute inset-0 flex items-center justify-center bg-black/45 text-white transition-opacity ${
                    active ? "opacity-100" : "opacity-0 group-hover:opacity-100"
                  }`}
                >
                  <Icon name={active && player.playing ? "pause" : "play"} fill size={17} />
                </span>
              </button>

              <div className="min-w-0 flex-1">
                <div className="flex items-center gap-1.5">
                  <button
                    type="button"
                    onClick={() => player.playMixedTracks(server, mixedQueueEntries, idx)}
                    className={`truncate text-left type-callout font-semibold hover:underline ${
                      active ? "text-accent-text" : ""
                    }`}
                  >
                    {g.title}
                  </button>
                  {(g.localItem || primary?.localItemId) && (
                    <span className="shrink-0 rounded bg-accent/15 px-1.5 py-0.5 text-[10px] font-semibold text-accent-text">
                      {t("music.localLossless")}
                    </span>
                  )}
                  {archivedMsg && (
                    <span className="shrink-0 rounded bg-fill px-1.5 py-0.5 text-[10px] font-medium text-accent-text">
                      {archivedMsg}
                    </span>
                  )}
                </div>
                <div className="flex items-center gap-1 truncate type-footnote text-text-secondary">
                  {primary?.artistId ? (
                    <Link
                      to="/music/artist/$pluginId/$artistId"
                      params={{ pluginId: primary.pluginId, artistId: primary.artistId }}
                      className="truncate hover:text-on-background hover:underline"
                    >
                      {g.artist}
                    </Link>
                  ) : (
                    <span className="truncate">{g.artist}</span>
                  )}
                  {g.album && (
                    <>
                      <span className="opacity-50">·</span>
                      {primary?.albumId ? (
                        <Link
                          to="/music/album/$pluginId/$albumId"
                          params={{ pluginId: primary.pluginId, albumId: primary.albumId }}
                          className="hidden truncate hover:text-on-background hover:underline sm:inline"
                        >
                          {g.album}
                        </Link>
                      ) : (
                        <span className="hidden truncate sm:inline">{g.album}</span>
                      )}
                    </>
                  )}
                </div>
              </div>

              {g.durationMs > 0 && (
                <span className="hidden shrink-0 type-caption text-text-tertiary tabular-nums md:inline">
                  {formatTrackTime(g.durationMs)}
                </span>
              )}

              {/* Source badge(s): click to expand inline version switcher when >1 source */}
              {sourceCount > 1 ? (
                <button
                  type="button"
                  onClick={() => setExpandedKey(expanded ? null : g.key)}
                  className="inline-flex shrink-0 items-center gap-1 rounded-full bg-fill px-2.5 py-0.5 type-caption font-medium text-text-secondary transition hover:bg-fill-selected hover:text-on-background"
                >
                  <span>{t("music.sourcesBadge", { count: sourceCount })}</span>
                  <Icon name="expand" size={12} className={`transition-transform ${expanded ? "rotate-180" : ""}`} />
                </button>
              ) : (
                <span className="hidden shrink-0 rounded-full bg-fill px-2.5 py-0.5 type-caption text-text-secondary lg:inline-block">
                  {g.localItem ? t("music.sourceLocal") : primary?.pluginName || ""}
                </span>
              )}

              {!g.localItem && primary && !primary.localItemId && !archivedMsg && (
                <button
                  type="button"
                  disabled={archiveMut.isPending}
                  onClick={() => {
                    archiveMut.mutate(
                      { kind: "track", tracks: [primary], title: primary.title, artist: primary.artist },
                      {
                        onSuccess: (res) => {
                          const msg =
                            res.statusMessage === "no_music_library"
                              ? t("music.archivedNoLibrary")
                              : res.queuedCount > 0
                                ? t("music.archivedQueued", { count: res.queuedCount })
                                : t("music.archivedAlreadyLocal");
                          setArchivedKeys((m) => ({ ...m, [g.key]: msg }));
                        },
                      },
                    );
                  }}
                  aria-label={t("music.archiveToLibrary")}
                  title={t("music.archiveToLibrary")}
                  className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-tertiary opacity-0 transition hover:bg-fill hover:text-on-background group-hover:opacity-100"
                >
                  <Icon name="downloads" size={15} />
                </button>
              )}

              <button
                type="button"
                onClick={() => {
                  if (g.localItem && musicPrefs.sourcePriority !== "streaming_first") {
                    player.enqueue(server, [g.localItem]);
                  } else if (primary) {
                    player.enqueueOnline(server, [primary]);
                  } else if (g.localItem) {
                    player.enqueue(server, [g.localItem]);
                  }
                }}
                aria-label={t("music.queue")}
                title={t("music.queue")}
                className="flex size-8 shrink-0 items-center justify-center rounded-full text-text-secondary hover:bg-fill hover:text-on-background"
              >
                <Icon name="add" size={16} />
              </button>
            </div>

            {/* Expandable inline multi-source chooser */}
            {expanded && (
              <div className="flex flex-wrap items-center gap-2 border-t border-border/40 bg-fill/35 px-4 py-2">
                {g.localItem && (
                  <button
                    type="button"
                    onClick={() => player.playTracks(server, [g.localItem!], 0)}
                    className="inline-flex items-center gap-1.5 rounded-full bg-accent/15 px-3 py-1 type-caption font-semibold text-accent-text hover:bg-accent/25"
                  >
                    <Icon name="play" fill size={11} />
                    <span>{t("music.sourceLocal")}</span>
                  </button>
                )}
                {g.onlineTracks.map((tr) => (
                  <button
                    key={`${tr.pluginId}:${tr.externalId}`}
                    type="button"
                    onClick={() => player.playOnlineTracks(server, [tr], 0)}
                    className="inline-flex items-center gap-1.5 rounded-full bg-surface px-3 py-1 type-caption font-medium text-on-background shadow-level1 hover:bg-fill-selected"
                  >
                    <Icon name="play" fill size={11} />
                    <span>{tr.pluginName}</span>
                    {tr.qualityHint && <span className="text-text-tertiary">{tr.qualityHint}</span>}
                  </button>
                ))}
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}
