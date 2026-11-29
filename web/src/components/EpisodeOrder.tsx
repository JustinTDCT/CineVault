import { useEffect, useState } from "react";
import { api, type EpisodeOrder, type Title } from "../api";
import { Dialog } from "./Dialog";
import { toast } from "./Toast";

/** Orders grouped by where they come from, TMDb's first. */
export function groupOrders(orders: EpisodeOrder[]): [string, EpisodeOrder[]][] {
  const out: [string, EpisodeOrder[]][] = [];
  for (const o of orders) {
    const g = out.find(([s]) => s === o.source);
    if (g) g[1].push(o);
    else out.push([o.source, [o]]);
  }
  return out;
}

/**
 * Which order a show's files number their episodes in: TMDb's aired order,
 * one of TMDb's episode groups (DVD, absolute…), or TheTVDB's orders when a
 * key is set. Choosing one fetches the episodes' details in that order.
 */
export function EpisodeOrderDialog({ title, onClose, onChanged }: { title: Title; onClose: () => void; onChanged: () => void }) {
  const [orders, setOrders] = useState<EpisodeOrder[] | null>(null);
  const [current, setCurrent] = useState("");
  const [chosen, setChosen] = useState("");
  const [saving, setSaving] = useState(false);
  const [problem, setProblem] = useState("");

  useEffect(() => {
    api.episodeOrders(title.id).then(
      (r) => {
        setOrders(r.orders);
        setCurrent(r.current);
        setChosen(r.current);
      },
      (e) => setProblem((e as Error).message),
    );
  }, [title.id]);

  async function save() {
    setSaving(true);
    setProblem("");
    try {
      const r = await api.setEpisodeOrder(title.id, chosen);
      toast(`Episode details fetched in the new order (${r.episodes} episodes).`);
      onChanged();
      onClose();
    } catch (e) {
      setProblem((e as Error).message);
      setSaving(false);
    }
  }

  return (
    <Dialog
      title="Episode order"
      subtitle={`How ${title.name}'s files number their episodes. Pick the order they follow, so each file gets the right episode's details.`}
      onClose={onClose}
      footer={
        <>
          {problem ? <span className="settings-result is-problem">{problem}</span> : null}
          <button className="cv-btn" onClick={onClose} disabled={saving}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={save} disabled={saving || !orders || chosen === current}>
            {saving ? "Fetching episodes…" : "Use this order"}
          </button>
        </>
      }
    >
      {!orders && !problem ? <p className="cv-caption">Loading the orders…</p> : null}
      {orders
        ? groupOrders(orders).map(([source, list]) => (
            <fieldset key={source} className="order-group">
              <legend>From {source}</legend>
              {list.map((o) => (
                <label key={o.id} className={`order-option${chosen === o.id ? " is-on" : ""}`}>
                  <input type="radio" name="episode-order" value={o.id} checked={chosen === o.id} onChange={() => setChosen(o.id)} />
                  <span>
                    <span className="order-name">
                      <strong>{o.name}</strong>
                      {o.id === current ? <span className="order-current">Now</span> : null}
                    </span>
                    {o.note ? <span className="cv-caption">{o.note}</span> : null}
                  </span>
                </label>
              ))}
            </fieldset>
          ))
        : null}
      {orders && !orders.some((o) => o.source === "TheTVDB") ? (
        <p className="cv-caption order-hint">TheTVDB's orders (DVD, absolute and others) show here when the server has a TheTVDB key.</p>
      ) : null}
    </Dialog>
  );
}
