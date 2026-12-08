import { useCallback, useEffect, useState } from "react";
import { api, type CollectionCard, type CollectionCounts, type CollectionItem, type CollectionPage as Page } from "../api";
import { countsLine, freshName, sections } from "../collections";
import { EditCollectionDialog, NewCollectionDialog, OrderEditorDialog } from "../components/CollectionDialogs";
import { Icon } from "../components/Icon";
import { PosterCard } from "../components/PosterCard";
import { Menu, type MenuItem } from "../components/TitleMenu";
import { toast } from "../components/Toast";
import { linkTo, navigate } from "../router";
import { useOptionalProfile } from "./AuthGate";


/** The collections page: every collection the person may see. */
export function CollectionsPage() {
  const who = useOptionalProfile();
  const admin = !who || who.profile.is_admin;
  const [list, setList] = useState<CollectionCard[] | null>(null);
  const [problem, setProblem] = useState("");
  const [making, setMaking] = useState(false);
  const load = useCallback(() => {
    api.collections().then(setList, (e) => setProblem((e as Error).message));
  }, []);
  useEffect(load, [load]);

  return (
    <section className="collections">
      <header className="cv-page-head collections-head">
        <div>
          <h1 className="cv-page-title">Collections</h1>
          <p className="cv-sub">Films and shows that go together, each with its own orders. Libraries keep their own sorting.</p>
        </div>
        {admin ? (
          <button className="cv-btn" onClick={() => setMaking(true)}>
            <Icon name="plus" /> New collection
          </button>
        ) : null}
      </header>
      {problem ? <p className="settings-notice">{problem}</p> : null}
      {list === null && !problem ? <p className="cv-caption">Loading…</p> : null}
      {list?.length === 0 ? (
        <p className="cv-caption collections-empty">
          No collections yet.{" "}
          {admin ? "Make one with New collection, or from a title's menu (Add to collection), or turn on Make collections from TMDb in Settings → Libraries." : ""}
        </p>
      ) : null}
      {list?.length ? (
        <div className="cv-grid">
          {list.map((c) => (
            <CollectionTile key={c.id} c={c} />
          ))}
        </div>
      ) : null}
      {making ? (
        <NewCollectionDialog
          onClose={() => setMaking(false)}
          onMade={(p) => {
            setMaking(false);
            navigate(`/collections/${p.collection.id}`);
          }}
        />
      ) : null}
    </section>
  );
}

export function CollectionTile({ c }: { c: CollectionCard }) {
  return (
    <article className="cv-card collection-card">
      <a className="cv-card__art" {...linkTo(`/collections/${c.id}`)} aria-label={c.name}>
        <Art url={c.poster_url} name={c.name} />
        <span className="collection-card__badge">{badge(c.counts)}</span>
      </a>
      <h3 className="cv-card__title">
        <a {...linkTo(`/collections/${c.id}`)}>{c.name}</a>
      </h3>
      <p className="cv-card__meta">{countsLine(c.counts)}</p>
    </article>
  );
}

function badge(c: CollectionCounts): string {
  const n = c.movies + c.shows;
  return `${n} ${n === 1 ? "title" : "titles"}`;
}

/** One collection: its titles in the chosen order, sections as headings,
 *  titles not in any library greyed. */
export function CollectionPage({ collectionId }: { collectionId: number }) {
  const [page, setPage] = useState<Page | null>(null);
  const [problem, setProblem] = useState("");
  const [dialog, setDialog] = useState<"edit" | "order" | null>(null);
  const load = useCallback(() => {
    api.collection(collectionId).then(setPage, (e) => setProblem((e as Error).message));
  }, [collectionId]);
  useEffect(load, [load]);

  if (!page) return problem ? <p className="settings-notice">{problem}</p> : <p className="cv-caption">Loading…</p>;
  const c = page.collection;
  const custom = page.order.startsWith("custom:") ? Number(page.order.slice(7)) : 0;

  async function choose(order: string) {
    try {
      setPage(await api.chooseCollectionOrder(collectionId, order));
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  async function removeEntry(it: CollectionItem) {
    const name = it.title?.name ?? it.entry!.name;
    try {
      setPage(await api.removeFromCollection(collectionId, it.entry!.id));
      toast(`Took ${name} out of ${c.name}.`);
    } catch (e) {
      toast((e as Error).message, true);
    }
  }
  async function newOrder() {
    try {
      const p = await api.newCollectionOrder(collectionId, freshName("Story order", c.orders.map((o) => o.name)), page!.order);
      setPage(p);
      setDialog("order");
    } catch (e) {
      toast((e as Error).message, true);
    }
  }

  return (
    <section className="collection">
      <header className="collection-hero" style={c.backdrop_url ? { backgroundImage: `url(${c.backdrop_url})` } : undefined}>
        <div className="collection-hero__shade">
          <a className="cv-linkish collection-hero__back" {...linkTo("/collections")}>
            ← Collections
          </a>
          <h1 className="cv-page-title">{c.name}</h1>
          <p className="cv-sub">{countsLine(page.counts)}</p>
          {c.description ? <p className="collection-hero__about">{c.description}</p> : null}
          <div className="collection-hero__actions">
            <label className="collection-order">
              <span>Order</span>
              <select className="cv-select" aria-label="Order" value={page.order} onChange={(e) => choose(e.target.value)}>
                {page.orders.map((o) => (
                  <option key={o.id} value={o.id}>
                    {o.name}
                  </option>
                ))}
              </select>
            </label>
            {page.can_edit ? (
              <>
                {custom ? (
                  <button className="cv-btn" onClick={() => setDialog("order")}>
                    Edit order…
                  </button>
                ) : null}
                <button className="cv-btn" onClick={newOrder} title="A custom order, starting from this one">
                  New order…
                </button>
                <button className="cv-btn" onClick={() => setDialog("edit")}>
                  Edit collection…
                </button>
              </>
            ) : null}
          </div>
        </div>
      </header>
      {sections(page.items).map((s, i) => (
        <div key={i} className="collection-section">
          {s.heading ? <h2 className="collection-section__head">{s.heading}</h2> : null}
          <div className="cv-grid">
            {s.items.map((it) => (
              <EntryCard
                key={it.entry!.id}
                it={it}
                onChanged={load}
                remove={page.can_edit ? () => removeEntry(it) : undefined}
                collectionName={c.name}
              />
            ))}
          </div>
        </div>
      ))}
      {page.items.length === 0 ? <p className="cv-caption">Nothing here yet. Add titles from their menus: Add to collection.</p> : null}
      {dialog === "edit" ? (
        <EditCollectionDialog
          page={page}
          onClose={() => setDialog(null)}
          onSaved={(p) => {
            setPage(p);
            setDialog(null);
          }}
          onDeleted={() => navigate("/collections")}
        />
      ) : null}
      {dialog === "order" && custom ? (
        <OrderEditorDialog
          page={page}
          orderId={custom}
          onClose={() => setDialog(null)}
          onSaved={(p) => {
            setPage(p);
            setDialog(null);
          }}
        />
      ) : null}
    </section>
  );
}

function EntryCard({
  it,
  onChanged,
  remove,
  collectionName,
}: {
  it: CollectionItem;
  onChanged: () => void;
  /** Takes it out of the collection (admins); undefined: not offered. */
  remove?: () => void;
  collectionName: string;
}) {
  const [menuAt, setMenuAt] = useState<{ x: number; y: number; above?: number } | null>(null);
  const extra: MenuItem[] = remove ? [{ kind: "item", id: "remove-collection", label: `Remove from ${collectionName}`, run: remove }] : [];
  if (it.title) return <PosterCard title={it.title} onChanged={onChanged} menuExtra={extra} />;
  const e = it.entry!;
  return (
    <article
      className="cv-card is-missing collection-missing"
      title="Not in your library"
      onContextMenu={
        remove
          ? (ev) => {
              ev.preventDefault();
              setMenuAt({ x: ev.clientX, y: ev.clientY });
            }
          : undefined
      }
    >
      {remove ? (
        <button
          type="button"
          className="cv-card__more"
          aria-label={`More for ${e.name}`}
          aria-haspopup="menu"
          onClick={(ev) => {
            const r = ev.currentTarget.getBoundingClientRect();
            setMenuAt({ x: r.left, y: r.bottom + 4, above: r.top });
          }}
        >
          <Icon name="more" />
        </button>
      ) : null}
      <div className="cv-card__art cv-card__art--missing">
        <Art url={e.poster_url} name={e.name} />
        <span className="collection-missing__label">Not in library</span>
      </div>
      <h3 className="cv-card__title">{e.name}</h3>
      <p className="cv-card__meta">{e.year ?? ""}</p>
      {menuAt ? <Menu items={extra} at={menuAt} label={`Actions for ${e.name}`} onClose={() => setMenuAt(null)} /> : null}
    </article>
  );
}

/** A poster, or the name when there's none or it doesn't load. */
function Art({ url, name }: { url?: string; name: string }) {
  const [failed, setFailed] = useState(false);
  if (!url || failed) return <span className="collection-card__blank">{name}</span>;
  return <img src={url} alt="" loading="lazy" onError={() => setFailed(true)} />;
}
