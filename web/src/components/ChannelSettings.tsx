import { api, type Channel } from "../api";
import { channelLabel, scopeLabel, sizeLine, togglePin, useChannels } from "../channels";
import { linkTo } from "../router";
import { toast } from "./Toast";

/** Settings → Channels: your channels, channels shared with you (Add),
 *  and server-wide ones you hid (Show). */
export function ChannelSettings() {
  const { list, reload } = useChannels();
  if (!list) return <p className="cv-caption">Loading…</p>;
  if (!list.subscribed) {
    return (
      <div className="cv-notice">
        <p>Channels come with a CineVault Cache subscription. Channels made before are kept and come back when the subscription does.</p>
      </div>
    );
  }
  const member = async (c: Channel, state: "added" | "hidden" | "", done: string) => {
    try {
      await api.channelMember(c.id, state);
      toast(done);
      reload();
    } catch (e) {
      toast((e as Error).message, true);
    }
  };
  const row = (c: Channel, action: React.ReactNode) => (
    <li key={c.id} className="channel-row">
      <div>
        <a {...linkTo(`/channels/${c.id}`)}>
          <strong>{channelLabel(c)}</strong>
        </a>
        <p className="cv-caption">
          {scopeLabel(c)}
          {c.owner_name && !c.mine ? ` · by ${c.owner_name}` : ""} · {sizeLine(c)}
          {c.rating ? ` · ${c.rating}` : ""}
        </p>
      </div>
      <div className="cv-actions">
        {list.channels.some((x) => x.id === c.id) ? (
          <button type="button" className="cv-btn cv-btn--small" onClick={() => togglePin(c, reload, toast)}>
            {c.pinned ? "Unpin" : "Pin"}
          </button>
        ) : null}
        {action}
      </div>
    </li>
  );
  return (
    <div className="channel-settings">
      <div className="cv-actions">
        <a className="cv-btn cv-btn--primary" {...linkTo("/channels/new")}>
          + New channel
        </a>
        <a className="cv-btn" {...linkTo("/guide")}>
          Guide
        </a>
      </div>

      <h3 className="cv-settings-subhead">Shared with you</h3>
      {list.offered.length ? (
        <ul className="channel-list">
          {list.offered.map((c) =>
            row(
              c,
              <button type="button" className="cv-btn cv-btn--small" onClick={() => member(c, "added", `${c.name} is on your channels.`)}>
                Add
              </button>,
            ),
          )}
        </ul>
      ) : (
        <p className="cv-caption">Nothing new. When someone shares a channel with you, it shows here to add.</p>
      )}

      <h3 className="cv-settings-subhead">Your channels</h3>
      {list.channels.length ? (
        <ul className="channel-list">
          {list.channels.map((c) =>
            row(
              c,
              c.editable ? (
                <a className="cv-btn cv-btn--small" {...linkTo(`/channels/${c.id}/edit`)}>
                  Edit…
                </a>
              ) : c.added ? (
                <button type="button" className="cv-btn cv-btn--small" onClick={() => member(c, "", `${c.name} is off your channels.`)}>
                  Remove
                </button>
              ) : c.scope === "server" ? (
                <button type="button" className="cv-btn cv-btn--small" onClick={() => member(c, "hidden", `${c.name} is hidden.`)}>
                  Hide
                </button>
              ) : null,
            ),
          )}
        </ul>
      ) : (
        <p className="cv-caption">No channels yet.</p>
      )}

      {list.hidden.length ? (
        <>
          <h3 className="cv-settings-subhead">Hidden</h3>
          <ul className="channel-list">
            {list.hidden.map((c) =>
              row(
                c,
                <button type="button" className="cv-btn cv-btn--small" onClick={() => member(c, "", `${c.name} is back.`)}>
                  Show
                </button>,
              ),
            )}
          </ul>
        </>
      ) : null}
    </div>
  );
}
