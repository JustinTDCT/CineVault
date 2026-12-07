import { useEffect, useState } from "react";
import { api, type Channel, type ChannelEntry } from "../api";
import { channelLetters, clock, entryTitle, guideBlock, togglePin, useChannels } from "../channels";
import { Icon } from "../components/Icon";
import { toast } from "../components/Toast";
import { linkTo, navigate } from "../router";

const HOURS = 4;

/** The Guide: every channel the person has, what's on now and over the next
 *  few hours. A slot tunes in live. */
export function GuidePage() {
  const { list, reload } = useChannels();
  const [data, setData] = useState<{ from: string; rows: { channel: Channel; entries: ChannelEntry[] }[] } | null>(null);
  const [problem, setProblem] = useState("");
  const [now, setNow] = useState(() => new Date());

  useEffect(() => {
    const load = () =>
      api.channelGuide(HOURS).then(
        (g) => {
          setData(g);
          setProblem("");
        },
        (e: Error) => setProblem(e.message),
      );
    load();
    const t = window.setInterval(() => {
      setNow(new Date());
      load();
    }, 60_000);
    return () => window.clearInterval(t);
  }, [list]);

  const from = data ? new Date(data.from) : new Date();
  const marks = Array.from({ length: HOURS * 2 }, (_, i) => new Date(from.getTime() + i * 30 * 60_000));
  const nowLeft = ((now.getTime() - from.getTime()) / (HOURS * 3600_000)) * 100;

  return (
    <section className="guide" aria-label="Guide">
      <header className="cv-page-head">
        <div>
          <h1 className="cv-page-title">Guide</h1>
          <p className="cv-sub">What's on your channels now and next. Choose anything on now to tune in.</p>
        </div>
        <a className="cv-btn" {...linkTo("/channels/new")}>
          + New channel
        </a>
      </header>
      {problem ? <p className="cv-notice cv-notice--error">{problem}</p> : null}
      {data && !data.rows.length ? (
        <p className="cv-sub">
          No channels yet. <a {...linkTo("/channels/new")}>Make one</a>, or add one someone shared in Settings → Channels.
        </p>
      ) : null}
      {data?.rows.length ? (
        <div className="guide-grid" role="grid" aria-label="Channels by time">
          <div className="guide-row guide-row--times" role="row">
            <div className="guide-channel" role="columnheader" />
            <div className="guide-pin-col" />
            <div className="guide-track">
              {marks.map((m, i) => (
                <span key={i} className="guide-time" style={{ left: `${(i / marks.length) * 100}%` }}>
                  {clock(m)}
                </span>
              ))}
            </div>
          </div>
          {data.rows.map(({ channel, entries }) => (
            <div key={channel.id} className="guide-row" role="row">
              <a className="guide-channel" {...linkTo(`/channels/${channel.id}`)} role="rowheader">
                <span className="guide-number">{channel.number}</span>
                <span className="channel-logo channel-logo--small" aria-hidden="true">
                  {channelLetters(channel.name)}
                </span>
                <span className="guide-name">{channel.name}</span>
              </a>
              <button
                type="button"
                className={`guide-pin${channel.pinned ? " is-on" : ""}`}
                aria-pressed={!!channel.pinned}
                aria-label={channel.pinned ? `Unpin ${channel.name} from the side menu` : `Pin ${channel.name} to the side menu`}
                title={channel.pinned ? "Pinned to your side menu (click to unpin)" : "Pin to your side menu"}
                onClick={() => togglePin(channel, reload, toast)}
              >
                <Icon name="pin" />
              </button>
              <div className="guide-track">
                {nowLeft >= 0 && nowLeft <= 100 ? <span className="guide-now" style={{ left: `${nowLeft}%` }} aria-hidden="true" /> : null}
                {entries.map((e) => {
                  const b = guideBlock(e, from, HOURS);
                  if (b.width <= 0) return null;
                  const onNow = new Date(e.start) <= now && now.getTime() < new Date(e.start).getTime() + e.seconds * 1000;
                  return (
                    <button
                      key={e.start}
                      type="button"
                      className={`guide-slot${onNow ? " is-now" : ""}`}
                      style={{ left: `${b.left}%`, width: `${b.width}%` }}
                      title={`${clock(e.start)} ${entryTitle(e)}`}
                      onClick={() => (onNow ? navigate(`/channels/${channel.id}?watch=live`) : navigate(`/channels/${channel.id}`))}
                    >
                      <span className="guide-slot__title">{entryTitle(e)}</span>
                      <span className="guide-slot__time">{clock(e.start)}</span>
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </div>
      ) : null}
    </section>
  );
}
