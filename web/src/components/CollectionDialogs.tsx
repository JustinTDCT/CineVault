import { useEffect, useMemo, useState } from "react";
import { api, type CollectionCard, type CollectionItem, type CollectionOrderItem, type CollectionPage, type Title } from "../api";
import { editorItems, move, moveTo } from "../collections";
import { Dialog } from "./Dialog";
import { Icon } from "./Icon";
import { Row } from "./SettingRow";
import { toast } from "./Toast";

const DISPLAY_CHOICES: [string, string][] = [
  ["both", "The collection and its titles"],
  ["card", "Only the collection"],
  ["members", "Only its titles"],
];

/** Makes a collection by hand, optionally with titles in it. */
export function NewCollectionDialog({ titles = [], onClose, onMade }: { titles?: Title[]; onClose: () => void; onMade: (p: CollectionPage) => void }) {
  const [name, setName] = useState("");
  const [description, setDescription] = useState("");
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  async function make() {
    setBusy(true);
    setProblem("");
    try {
      onMade(await api.createCollection(name.trim(), description.trim(), titles.map((t) => t.id)));
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  }
  return (
    <Dialog
      title="New collection"
      subtitle={titles.length ? `With ${titles.map((t) => t.name).join(", ")}.` : "Add titles from their menus, or from the collection's page later."}
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={make} disabled={busy || !name.trim()}>
            {busy ? "Making…" : "Make collection"}
          </button>
        </>
      }
    >
      <div className="cv-settings-group library-editor">
        <Row label="Name">
          <input className="cv-input" aria-label="Collection name" value={name} onChange={(e) => setName(e.target.value)} maxLength={200} autoFocus />
        </Row>
        <Row label="Description" note="Optional, shown at the top of its page.">
          <textarea className="cv-textarea" aria-label="Description" value={description} onChange={(e) => setDescription(e.target.value)} rows={3} />
        </Row>
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}

/** A collection's name, description, how it shows in libraries, its
 *  default order; and deleting it. */
export function EditCollectionDialog({
  page,
  onClose,
  onSaved,
  onDeleted,
}: {
  page: CollectionPage;
  onClose: () => void;
  onSaved: (p: CollectionPage) => void;
  onDeleted: () => void;
}) {
  const c = page.collection;
  const [name, setName] = useState(c.name);
  const [description, setDescription] = useState(c.description);
  const [display, setDisplay] = useState<string>(c.display);
  const [order, setOrder] = useState(c.default_order);
  const [confirm, setConfirm] = useState(false);
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);

  async function save() {
    setBusy(true);
    setProblem("");
    try {
      onSaved(await api.editCollection(c.id, { name: name.trim(), description: description.trim(), display, default_order: order }));
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  }
  async function remove() {
    setBusy(true);
    try {
      await api.deleteCollection(c.id);
      toast(`Deleted ${c.name}. Its titles are still in their libraries.`);
      onDeleted();
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  }

  return (
    <Dialog
      wide
      title={c.name}
      subtitle="Nothing changes until you save."
      onClose={onClose}
      footer={
        <>
          {confirm ? (
            <button className="cv-btn cv-btn--danger library-editor__delete" onClick={remove} disabled={busy}>
              Delete the collection
            </button>
          ) : (
            <button className="cv-btn cv-btn--danger-quiet library-editor__delete" onClick={() => setConfirm(true)}>
              Delete…
            </button>
          )}
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={save} disabled={busy || !name.trim()}>
            {busy ? "Saving…" : "Save"}
          </button>
        </>
      }
    >
      <div className="cv-settings-group library-editor">
        {confirm ? (
          <p className="settings-result is-problem">
            Deleting takes away the collection, its orders and its "Not in library" entries. The titles stay in their libraries.
            {c.tmdb_collection_id ? " It won't be made from TMDb again." : ""}
          </p>
        ) : null}
        <Row label="Name">
          <input className="cv-input" aria-label="Collection name" value={name} onChange={(e) => setName(e.target.value)} maxLength={200} />
        </Row>
        <Row label="Description">
          <textarea className="cv-textarea" aria-label="Description" value={description} onChange={(e) => setDescription(e.target.value)} rows={3} />
        </Row>
        <Row label="In library grids" note="Show the collection's card, its titles, or both. (Library grids follow this from the next update.)">
          <select className="cv-select" aria-label="In library grids" value={display} onChange={(e) => setDisplay(e.target.value)}>
            {DISPLAY_CHOICES.map(([v, l]) => (
              <option key={v} value={v}>
                {l}
              </option>
            ))}
          </select>
        </Row>
        <Row label="Default order" note="What people see until they choose another; each person's choice is remembered.">
          <select className="cv-select" aria-label="Default order" value={order} onChange={(e) => setOrder(e.target.value)}>
            {page.orders.map((o) => (
              <option key={o.id} value={o.id}>
                {o.name}
              </option>
            ))}
          </select>
        </Row>
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}

/** What an entry is called in the editor. */
function entryLabel(it: CollectionItem | undefined): string {
  if (!it?.entry) return "?";
  const name = it.title?.name ?? it.entry.name;
  const year = it.title?.year ?? it.entry.year;
  return `${name}${year ? ` (${year})` : ""}${it.title ? "" : " · not in library"}`;
}

/** Edits a custom order: drag or move entries, add, rename and remove
 *  sections, rename the order, delete it, and take entries out of the
 *  collection. */
export function OrderEditorDialog({
  page,
  orderId,
  onClose,
  onSaved,
}: {
  page: CollectionPage;
  orderId: number;
  onClose: () => void;
  onSaved: (p: CollectionPage) => void;
}) {
  const c = page.collection;
  const order = c.orders.find((o) => o.id === orderId);
  const byEntry = useMemo(() => new Map(page.items.filter((it) => it.entry).map((it) => [it.entry!.id, it])), [page.items]);
  const [name, setName] = useState(order?.name ?? "");
  const [items, setItems] = useState<CollectionOrderItem[]>(() => editorItems(page.items));
  const [removed, setRemoved] = useState<number[]>([]);
  const [dragging, setDragging] = useState<number | null>(null);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);

  async function save() {
    setBusy(true);
    setProblem("");
    try {
      let p: CollectionPage | null = null;
      for (const id of removed) p = await api.removeFromCollection(c.id, id);
      p = await api.saveCollectionOrder(
        c.id,
        orderId,
        name.trim(),
        items.filter((it) => !it.entry_id || !removed.includes(it.entry_id)).map((it) => (it.entry_id ? it : { section: it.section?.trim() })),
      );
      onSaved(p);
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  }
  async function remove() {
    setBusy(true);
    try {
      onSaved(await api.deleteCollectionOrder(c.id, orderId));
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  }

  return (
    <Dialog
      wide
      title={`Edit ${order?.name ?? "order"}`}
      subtitle="Drag rows, or use the arrows. Sections are headings on the collection's page. Nothing changes until you save."
      onClose={onClose}
      footer={
        <>
          {confirmDelete ? (
            <button className="cv-btn cv-btn--danger library-editor__delete" onClick={remove} disabled={busy}>
              Delete this order
            </button>
          ) : (
            <button className="cv-btn cv-btn--danger-quiet library-editor__delete" onClick={() => setConfirmDelete(true)}>
              Delete order…
            </button>
          )}
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button
            className="cv-btn cv-btn--primary"
            onClick={save}
            disabled={busy || !name.trim() || items.some((it) => !it.entry_id && !it.section?.trim())}
          >
            {busy ? "Saving…" : "Save"}
          </button>
        </>
      }
    >
      <div className="cv-settings-group library-editor">
        <Row label="Order name">
          <input className="cv-input" aria-label="Order name" value={name} onChange={(e) => setName(e.target.value)} maxLength={100} />
        </Row>
        <ol className="order-editor" aria-label="Entries in order">
          {items.map((it, i) => {
            const gone = !!it.entry_id && removed.includes(it.entry_id);
            return (
              <li
                key={it.entry_id ? `e${it.entry_id}` : `s${i}`}
                className={`order-editor__row${it.entry_id ? "" : " is-section"}${gone ? " is-removed" : ""}${dragging === i ? " is-dragging" : ""}`}
                draggable
                onDragStart={() => setDragging(i)}
                onDragOver={(e) => {
                  e.preventDefault();
                  if (dragging !== null && dragging !== i) {
                    setItems((x) => moveTo(x, dragging, i));
                    setDragging(i);
                  }
                }}
                onDragEnd={() => setDragging(null)}
              >
                <span className="order-editor__grip" aria-hidden="true">
                  ⋮⋮
                </span>
                {it.entry_id ? (
                  <span className="order-editor__name">{entryLabel(byEntry.get(it.entry_id))}</span>
                ) : (
                  <input
                    className="cv-input order-editor__section"
                    aria-label={`Section ${i + 1}`}
                    placeholder="Section name"
                    value={it.section ?? ""}
                    onChange={(e) => setItems((x) => x.map((y, j) => (j === i ? { section: e.target.value } : y)))}
                  />
                )}
                <button type="button" className="cv-btn cv-btn--small" aria-label="Move up" onClick={() => setItems((x) => move(x, i, -1))} disabled={i === 0}>
                  ↑
                </button>
                <button
                  type="button"
                  className="cv-btn cv-btn--small"
                  aria-label="Move down"
                  onClick={() => setItems((x) => move(x, i, 1))}
                  disabled={i === items.length - 1}
                >
                  ↓
                </button>
                {it.entry_id ? (
                  <button
                    type="button"
                    className="cv-btn cv-btn--small"
                    onClick={() => setRemoved((r) => (gone ? r.filter((x) => x !== it.entry_id) : [...r, it.entry_id!]))}
                    title="Takes it out of the collection (not out of its library)"
                  >
                    {gone ? "Keep" : "Take out"}
                  </button>
                ) : (
                  <button type="button" className="cv-btn cv-btn--small" onClick={() => setItems((x) => x.filter((_, j) => j !== i))}>
                    Remove
                  </button>
                )}
              </li>
            );
          })}
        </ol>
        <div className="library-editor__add">
          <button type="button" className="cv-btn cv-btn--small" onClick={() => setItems((x) => [{ section: "" }, ...x])}>
            <Icon name="plus" /> Add a section
          </button>
          <span className="cv-caption">New sections start at the top; drag them into place.</span>
        </div>
        {confirmDelete ? <p className="settings-result is-problem">Deleting the order keeps the collection and its titles.</p> : null}
        {removed.length ? (
          <p className="settings-result">
            {removed.length === 1 ? "1 title" : `${removed.length} titles`} will be taken out of the collection, and out of its other orders. They stay
            in their libraries.
          </p>
        ) : null}
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}

/** Adds a title to a collection, or to a new one. */
export function AddToCollectionDialog({ title, onClose }: { title: Title; onClose: () => void }) {
  const [list, setList] = useState<CollectionCard[] | null>(null);
  const [chosen, setChosen] = useState<string>("");
  const [making, setMaking] = useState(false);
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    api.collections().then(
      (cs) => {
        setList(cs);
        setChosen(cs.length ? String(cs[0].id) : "");
        setMaking(cs.length === 0);
      },
      (e) => setProblem((e as Error).message),
    );
  }, []);
  if (making) {
    return (
      <NewCollectionDialog
        titles={[title]}
        onClose={onClose}
        onMade={(p) => {
          toast(`Made ${p.collection.name} with ${title.name}.`);
          onClose();
        }}
      />
    );
  }
  async function add() {
    setBusy(true);
    try {
      const p = await api.addToCollection(Number(chosen), [title.id]);
      toast(`Added ${title.name} to ${p.collection.name}.`);
      onClose();
    } catch (e) {
      setProblem((e as Error).message);
      setBusy(false);
    }
  }
  return (
    <Dialog
      title="Add to collection"
      subtitle={title.name}
      onClose={onClose}
      footer={
        <>
          <button className="cv-btn" onClick={() => setMaking(true)}>
            New collection…
          </button>
          <button className="cv-btn" onClick={onClose}>
            Cancel
          </button>
          <button className="cv-btn cv-btn--primary" onClick={add} disabled={busy || !chosen}>
            Add
          </button>
        </>
      }
    >
      <div className="cv-settings-group library-editor">
        {list === null && !problem ? <p className="cv-caption">Loading…</p> : null}
        {list?.length ? (
          <Row label="Collection">
            <select className="cv-select" aria-label="Collection" value={chosen} onChange={(e) => setChosen(e.target.value)}>
              {list.map((c) => (
                <option key={c.id} value={c.id}>
                  {c.name}
                </option>
              ))}
            </select>
          </Row>
        ) : null}
        {problem ? <p className="settings-result is-problem">{problem}</p> : null}
      </div>
    </Dialog>
  );
}
