// Copyright (c) 2015-2026 The Decred developers
// Use of this source code is governed by an ISC
// license that can be found in the LICENSE file.

import { FormEvent, MouseEvent, ReactNode, useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { toYMDTime } from '../../utils/date';
import { useLatestRequest } from '../../hooks/useLatestRequest';
import { isImageMime, toEmbedSegment } from './embedParser';
import { EmbedRenderer } from './embedRender';
import {
  ArrowLeft,
  ArrowRight,
  FileText,
  Globe,
  Home,
  Pencil,
  Plus,
  RefreshCw,
  Trash2,
} from 'lucide-react';
import {
  BisonrelayFetchedPage,
  BisonrelayLocalPage,
  BisonrelayPageFormField,
  BisonrelayPageSegment,
  BisonrelayContact,
  checkBisonrelayPageFields,
  deleteBisonrelayLocalPage,
  fetchBisonrelayPage,
  getBisonrelayContacts,
  getBisonrelayIdentity,
  getBisonrelayLocalPage,
  listBisonrelayLocalPages,
  saveBisonrelayLocalPage,
} from '../../services/bisonrelayApi';
import { AuthorAvatar } from './AuthorAvatar';
import { BisonrelayUserBar } from './BisonrelayUserBar';
import { BisonrelayEditor, composeBRBody, EditorEmbedMap } from './editor';
import { isArticlePath, isBlogManaged, rebuildBlogIndex } from '../../services/bisonrelayStoreBlog';
import { BisonrelayStoreModePanel } from './BisonrelayStoreMode';
import { BisonrelayStoreManager } from './BisonrelayStoreManager';
import { BR_PROSE_CLASSES } from './bisonrelayProse';
import { LnPayChip } from './LnPayChip';
import { ImageViewerModal, ViewerImage } from './ImageViewerModal';
import { identityToHex } from '../../utils/identity';
import { apiError } from '../../utils/apiError';
import { navigateTo } from './BrSidebar';
import { displayNick } from './bisonrelayNick';
import { useAlert, useConfirm } from '../common/DialogProvider';
import { shorten } from '../../utils/text';

// The page hash is '/'-delimited, so the base64 identity cannot go in it; hex
// is safe and is what brclientd's /pages/fetch expects.
type View =
  | { kind: 'mine' }
  | { kind: 'new' }
  | { kind: 'edit'; name: string }
  | { kind: 'visit'; uid: string; path: string[] };

// decodeSegments decodes percent-encoded path segments, or returns null when
// any segment is malformed. Invisible control and format characters (bidi
// overrides, zero-width) are dropped so the path shown is the path fetched.
export const decodeSegments = (segs: string[]): string[] | null => {
  try {
    return segs.map((s) => decodeURIComponent(s).replace(/[\p{Cc}\p{Cf}]/gu, ''));
  } catch {
    return null;
  }
};

// readHash parses the Pages sub-route out of the URL hash:
//   #pages, #pages/mine          -> My Pages list
//   #pages/new                   -> new local page editor
//   #pages/edit/<name>           -> edit a local page
//   #pages/visit/<uid>/<path...> -> view a (local or remote) page
export const readHash = (): View => parseHash(window.location.hash);

export const parseHash = (hash: string): View => {
  const h = hash.replace(/^#/, '');
  if (!h.startsWith('pages')) return { kind: 'mine' };
  const rest = h.slice('pages'.length).replace(/^\//, '');
  if (rest === '' || rest === 'mine') return { kind: 'mine' };
  if (rest === 'new') return { kind: 'new' };
  if (rest.startsWith('edit/')) {
    const name = decodeSegments([rest.slice('edit/'.length)]);
    return name ? { kind: 'edit', name: name[0] } : { kind: 'mine' };
  }
  // Bare "visit" (no uid) is the address-book landing: pick a contact to visit.
  if (rest === 'visit') return { kind: 'visit', uid: '', path: [] };
  if (rest.startsWith('visit/')) {
    const segs = decodeSegments(rest.slice('visit/'.length).split('/').filter(Boolean));
    if (!segs) return { kind: 'mine' };
    const uid = segs.shift() ?? '';
    return { kind: 'visit', uid, path: segs.length ? segs : ['index.md'] };
  }
  return { kind: 'mine' };
};

export const BisonrelayPages = () => {
  const [view, setView] = useState<View>(readHash);
  const [ownId, setOwnId] = useState<string>('');

  useEffect(() => {
    const onHashChange = () => setView(readHash());
    window.addEventListener('hashchange', onHashChange);
    return () => window.removeEventListener('hashchange', onHashChange);
  }, []);

  useEffect(() => {
    getBisonrelayIdentity()
      .then((id) => setOwnId(identityToHex(id.identity ?? '')))
      .catch(() => {
        /* identity unavailable; "view my page" stays disabled */
      });
  }, []);

  const content = (() => {
    switch (view.kind) {
      case 'new':
        return <PageEditorView ownId={ownId} />;
      case 'edit':
        return <PageEditorView ownId={ownId} name={view.name} />;
      case 'visit':
        return view.uid ? (
          <PageView
            key={`${view.uid}/${view.path.join('/')}`}
            initialUid={view.uid}
            initialPath={view.path.length ? view.path : ['index.md']}
            ownId={ownId}
          />
        ) : (
          <VisitContactsView />
        );
      default:
        return <MyPagesView ownId={ownId} />;
    }
  })();

  const section: 'mine' | 'visit' = view.kind === 'visit' ? 'visit' : 'mine';

  return (
    <div className="flex flex-col md:flex-row gap-4">
      <PagesSidebar active={section} ownId={ownId} />
      <div className="flex-1 min-w-0">{content}</div>
    </div>
  );
};

const PagesSidebar = ({ active, ownId }: { active: 'mine' | 'visit'; ownId: string }) => {
  const items: { id: 'mine' | 'visit'; label: string; hash: string; icon: typeof FileText }[] = [
    { id: 'mine', label: 'My Pages', hash: 'pages', icon: FileText },
    { id: 'visit', label: 'Visit', hash: 'pages/visit', icon: Globe },
  ];
  return (
    <aside className="md:w-44 shrink-0 rounded-xl bg-gradient-card border border-border/50 p-2 md:self-start">
      <nav className="flex md:flex-col gap-1 overflow-x-auto overflow-y-hidden md:overflow-visible">
        {items.map((item) => {
          const isActive = item.id === active;
          const Icon = item.icon;
          return (
            <button
              key={item.id}
              type="button"
              onClick={() => navigateTo(item.hash)}
              className={`shrink-0 whitespace-nowrap md:w-full px-3 py-2 rounded-md text-sm flex items-center gap-2 text-left transition-colors ${
                isActive
                  ? 'bg-primary/20 text-primary font-semibold'
                  : 'text-muted-foreground hover:bg-muted/30 hover:text-foreground'
              }`}
            >
              <Icon className="h-4 w-4 shrink-0" />
              <span>{item.label}</span>
            </button>
          );
        })}
      </nav>
      {ownId && (
        <button
          type="button"
          onClick={() => navigateTo(`pages/visit/${ownId}/index.md`)}
          className="mt-3 w-full px-3 py-2 rounded-md text-xs flex items-center gap-2 text-left text-muted-foreground hover:bg-muted/30 hover:text-foreground transition-colors"
          title="Render your own hosted page as visitors see it"
        >
          <Home className="h-3.5 w-3.5 shrink-0" />
          <span>Preview my page</span>
        </button>
      )}
    </aside>
  );
};

// ---- Visit (address book) ------------------------------------------------

// VisitContactsView is the address-book landing for "Visit": a grid of contacts
// (avatar + nick); picking one opens that contact's hosted index.md over BR.
const VisitContactsView = () => {
  const [contacts, setContacts] = useState<BisonrelayContact[] | null>(null);
  const [err, setErr] = useState<string | null>(null);

  useEffect(() => {
    getBisonrelayContacts()
      .then((cs) => {
        const withId = cs.filter((c) => c.id?.identity);
        withId.sort((a, b) =>
          displayNick(a).toLowerCase().localeCompare(displayNick(b).toLowerCase()),
        );
        setContacts(withId);
        setErr(null);
      })
      .catch((e: any) => setErr(apiError(e, 'Could not load contacts')));
  }, []);

  return (
    <div className="space-y-4">
      <div>
        <h2 className="text-lg font-semibold">Visit a contact&apos;s site</h2>
        <p className="text-xs text-muted-foreground">
          Pick a contact to open the pages they host over Bison Relay.
        </p>
      </div>
      {err && (
        <div className="rounded-md border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-sm text-rose-300">
          {err}
        </div>
      )}
      {contacts === null ? (
        <div className="text-sm text-muted-foreground">Loading contacts…</div>
      ) : contacts.length === 0 ? (
        <div className="rounded-xl border border-border/50 bg-gradient-card p-6 text-sm text-muted-foreground">
          No contacts yet. Add some from the chat first, then come back to visit their pages.
        </div>
      ) : (
        <div className="grid grid-cols-2 sm:grid-cols-3 md:grid-cols-4 gap-3">
          {contacts.map((c) => {
            const uid = c.id?.identity ?? '';
            const nick = displayNick(c);
            return (
              <button
                key={uid}
                type="button"
                onClick={() => navigateTo(`pages/visit/${uid}/index.md`)}
                title={`Visit ${nick}'s pages`}
                className="flex flex-col items-center gap-2 rounded-xl border border-border/50 bg-gradient-card p-4 text-center transition-colors hover:border-primary/30 hover:bg-muted/20"
              >
                <AuthorAvatar uid={uid} nick={nick} avatarB64={c.id?.avatar} size="lg" />
                <span className="text-sm font-medium text-foreground truncate max-w-full">{nick}</span>
              </button>
            );
          })}
        </div>
      )}
    </div>
  );
};

// ---- My Pages (hosting) --------------------------------------------------

const MyPagesView = ({ ownId }: { ownId: string }) => {
  const confirmAction = useConfirm();
  const showAlert = useAlert();
  const [pages, setPages] = useState<BisonrelayLocalPage[]>([]);
  const [err, setErr] = useState<string | null>(null);
  const [loading, setLoading] = useState(true);
  const [hostMode, setHostMode] = useState<'off' | 'pages' | 'store'>('off');

  const refresh = useCallback(() => {
    setLoading(true);
    listBisonrelayLocalPages()
      .then((p) => {
        setPages(p);
        setErr(null);
      })
      .catch((e: any) => setErr(apiError(e, 'Could not load pages')))
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    refresh();
  }, [refresh]);

  const onDelete = async (name: string) => {
    const ok = await confirmAction({
      title: 'Delete page?',
      body: `Delete page "${name}"? This cannot be undone.`,
      confirmLabel: 'Delete',
      tone: 'danger',
    });
    if (!ok) return;
    try {
      await deleteBisonrelayLocalPage(name);
      refresh();
    } catch (e: any) {
      setErr(apiError(e, 'Delete failed'));
    }
  };

  const [rebuilding, setRebuilding] = useState(false);
  const onRebuildBlog = async () => {
    const ok = await confirmAction({
      title: 'Rebuild blog index?',
      body: 'Rebuild index.md as a blog landing from your articles/ pages? This overwrites index.md.',
      confirmLabel: 'Rebuild',
    });
    if (!ok) return;
    setRebuilding(true);
    try {
      const n = await rebuildBlogIndex();
      setErr(null);
      refresh();
      void showAlert({
        title: 'Blog index rebuilt',
        body: `Blog index rebuilt from ${n} article${n === 1 ? '' : 's'}.`,
      });
    } catch (e: any) {
      setErr(apiError(e, 'Could not rebuild blog index'));
    } finally {
      setRebuilding(false);
    }
  };

  return (
    <div className="space-y-4">
      <BisonrelayStoreModePanel onModeChange={(m) => setHostMode(m.mode)} />

      {hostMode === 'store' ? (
        <BisonrelayStoreManager />
      ) : (
        <>
      {hostMode === 'off' && (
        <div className="rounded-md border border-amber-500/40 bg-amber-500/10 px-3 py-2 text-xs text-amber-300">
          Hosting is deactivated. These pages are saved on disk but are not served over Bison Relay
          until you switch hosting to static pages above.
        </div>
      )}
      <div className="flex items-center justify-between">
        <div>
          <h2 className="text-lg font-semibold">My Pages</h2>
          <p className="text-xs text-muted-foreground">
            Markdown pages you host. Others fetch them over Bison Relay; index.md is your root.
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={onRebuildBlog}
            disabled={rebuilding}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-muted/40 text-foreground text-sm font-medium hover:bg-muted/60 disabled:opacity-50 transition-colors"
            title="Generate index.md as a blog feed from your articles/ pages"
          >
            {rebuilding ? 'Rebuilding…' : 'Rebuild blog index'}
          </button>
          <button
            type="button"
            onClick={() => navigateTo('pages/new')}
            className="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-md bg-primary/20 text-primary text-sm font-semibold hover:bg-primary/30 transition-colors"
          >
            <Plus className="h-4 w-4" />
            New page
          </button>
        </div>
      </div>

      {err && (
        <div className="rounded-md border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-sm text-rose-300">
          {err}
        </div>
      )}

      {loading ? (
        <div className="text-sm text-muted-foreground">Loading…</div>
      ) : pages.length === 0 ? (
        <div className="rounded-xl border border-border/50 bg-gradient-card p-6 text-sm text-muted-foreground">
          No pages yet. Create one to start hosting.
        </div>
      ) : (
        <ul className="rounded-xl border border-border/50 bg-gradient-card divide-y divide-border/40">
          {pages.map((p) => (
            <li key={p.name} className="flex items-center gap-3 px-4 py-3">
              <FileText className="h-4 w-4 text-muted-foreground shrink-0" />
              <div className="flex-1 min-w-0">
                <div className="font-mono text-sm truncate">{p.name}</div>
                <div className="text-[11px] text-muted-foreground">
                  {p.size} bytes · {toYMDTime(new Date(p.modified * 1000))}
                </div>
              </div>
              {ownId && (
                <button
                  type="button"
                  onClick={() => navigateTo(`pages/visit/${ownId}/${encodeURIComponent(p.name)}`)}
                  className="px-2 py-1 rounded text-xs text-muted-foreground hover:text-foreground hover:bg-muted/30"
                  title="Preview as visitors see it"
                >
                  <Globe className="h-4 w-4" />
                </button>
              )}
              <button
                type="button"
                onClick={() => navigateTo(`pages/edit/${encodeURIComponent(p.name)}`)}
                className="px-2 py-1 rounded text-xs text-muted-foreground hover:text-foreground hover:bg-muted/30"
                title="Edit"
              >
                <Pencil className="h-4 w-4" />
              </button>
              <button
                type="button"
                onClick={() => onDelete(p.name)}
                className="px-2 py-1 rounded text-xs text-rose-400 hover:text-rose-300 hover:bg-rose-500/10"
                title="Delete"
              >
                <Trash2 className="h-4 w-4" />
              </button>
            </li>
          ))}
        </ul>
      )}
        </>
      )}
    </div>
  );
};

const PageEditorView = ({ ownId, name }: { ownId: string; name?: string }) => {
  const editing = !!name;
  const [fileName, setFileName] = useState(name ?? '');
  const [body, setBody] = useState('');
  const [embeds, setEmbeds] = useState<EditorEmbedMap>({});
  const [err, setErr] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [loaded, setLoaded] = useState(!editing);

  useEffect(() => {
    if (!editing || !name) return;
    getBisonrelayLocalPage(name)
      .then((content) => {
        setBody(content);
        setLoaded(true);
      })
      .catch((e: any) => {
        setErr(apiError(e, 'Could not load page'));
        setLoaded(true);
      });
  }, [editing, name]);

  const normalizedName = (raw: string): string => {
    const trimmed = raw.trim();
    if (!trimmed) return '';
    return trimmed.endsWith('.md') ? trimmed : `${trimmed}.md`;
  };

  const onSave = async () => {
    const finalName = normalizedName(fileName);
    // A .md file, optionally under subdirectories (docs/intro.md); mirrors
    // brclientd's pageNameRE. The ".." guard keeps it inside PagesDir.
    if (!/^([A-Za-z0-9_.-]+\/)*[A-Za-z0-9_.-]+\.md$/.test(finalName) || finalName.includes('..')) {
      setErr('Name must be a .md file (letters, digits, dash, underscore, dot; / for subfolders).');
      return;
    }
    setSaving(true);
    try {
      await saveBisonrelayLocalPage(finalName, composeBRBody(body, embeds));
      // When an article is saved into a managed blog, refresh the generated
      // index.md so the new/edited article appears in the listing.
      if (isArticlePath(finalName)) {
        try {
          if (await isBlogManaged()) await rebuildBlogIndex();
        } catch {
          /* best-effort; the index can be rebuilt manually */
        }
      }
      navigateTo('pages');
    } catch (e: any) {
      setErr(apiError(e, 'Save failed'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <div className="space-y-4">
      <div className="flex items-center justify-between">
        <h2 className="text-lg font-semibold">{editing ? `Edit ${name}` : 'New page'}</h2>
        <button
          type="button"
          onClick={() => navigateTo('pages')}
          className="text-sm text-muted-foreground hover:text-foreground"
        >
          Cancel
        </button>
      </div>

      {err && (
        <div className="rounded-md border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-sm text-rose-300">
          {err}
        </div>
      )}

      <label className="block">
        <span className="text-xs text-muted-foreground">File name</span>
        <input
          type="text"
          value={fileName}
          disabled={editing}
          onChange={(e) => setFileName(e.target.value)}
          placeholder="about.md"
          className="mt-1 w-full max-w-xs rounded-md border border-border bg-background px-3 py-1.5 text-sm font-mono disabled:opacity-60"
        />
      </label>

      {loaded && (
        <BisonrelayEditor
          value={body}
          onChange={setBody}
          embeds={embeds}
          onEmbedsChange={setEmbeds}
          features={{ pageBlocks: true }}
          placeholder="# My page&#10;&#10;Write markdown here. Link other pages with [text](other.md)."
        />
      )}

      <div className="flex justify-end gap-2">
        <button
          type="button"
          onClick={onSave}
          disabled={saving || !ownId}
          className="px-4 py-1.5 rounded-md bg-primary/20 text-primary text-sm font-semibold hover:bg-primary/30 disabled:opacity-50 transition-colors"
        >
          {saving ? 'Saving…' : 'Save page'}
        </button>
      </div>
    </div>
  );
};

// ---- Viewer (fetch + render + navigate) ----------------------------------

interface PageTarget {
  uid: string;
  path: string[];
  sessionId: number;
  parentPage: number;
}

const PageView = ({
  initialUid,
  initialPath,
  ownId,
}: {
  initialUid: string;
  initialPath: string[];
  ownId: string;
}) => {
  const [history, setHistory] = useState<PageTarget[]>([
    { uid: initialUid, path: initialPath, sessionId: 0, parentPage: 0 },
  ]);
  const [cursor, setCursor] = useState(0);
  const [page, setPage] = useState<BisonrelayFetchedPage | null>(null);
  const [segments, setSegments] = useState<BisonrelayPageSegment[]>([]);
  const [loading, setLoading] = useState(false);
  const [err, setErr] = useState<string | null>(null);
  // Contacts power the page-owner info bar (avatar, nick, tip, user menu) shown
  // when visiting someone else's pages.
  const [contacts, setContacts] = useState<BisonrelayContact[]>([]);

  const current = history[cursor];

  // Load contacts once, and on demand after a menu action (e.g. a rename).
  // Failure is non-fatal: the info bar just won't render for an unknown uid.
  const refreshContacts = useCallback(() => {
    getBisonrelayContacts()
      .then(setContacts)
      .catch(() => {});
  }, []);
  useEffect(() => {
    refreshContacts();
  }, [refreshContacts]);

  const peerContact = contacts.find((c) => c.id?.identity === current?.uid);

  // A page reply is shown only while its page is still the one being visited:
  // navigating starts a new request, and a slow host's late reply is dropped.
  const pageReq = useLatestRequest();

  const load = useCallback(async (target: PageTarget): Promise<PageTarget> => {
    const current = pageReq.start();
    setLoading(true);
    setErr(null);
    try {
      const res = await fetchBisonrelayPage({
        uid: target.uid,
        path: target.path,
        session_id: target.sessionId || undefined,
        parent_page: target.parentPage || undefined,
      });
      if (!current()) return target;
      setPage(res);
      setSegments(res.segments ?? []);
      if (res.status !== 200) {
        setErr(`Page returned status ${res.status}.`);
      }
      return { ...target, sessionId: res.session_id, parentPage: res.page_id };
    } catch (e: any) {
      if (!current()) return target;
      setErr(apiError(e, 'Fetch failed'));
      setPage(null);
      setSegments([]);
      return target;
    } finally {
      if (current()) setLoading(false);
    }
  }, [pageReq]);

  // (Re)load whenever the cursor moves to a target whose page isn't shown yet.
  useEffect(() => {
    let cancelled = false;
    load(history[cursor]).then((updated) => {
      if (cancelled) return;
      // Persist the session id learned from the reply onto this history slot
      // so navigation within the session reuses it.
      setHistory((h) => h.map((t, i) => (i === cursor ? updated : t)));
    });
    return () => {
      cancelled = true;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [cursor]);

  // navigate pushes a new target (truncating any forward history). Same-uid
  // navigation reuses the current session for continuity; a different uid
  // starts a fresh session.
  const navigate = useCallback(
    (uid: string, path: string[]) => {
      setHistory((h) => {
        const base = h.slice(0, cursor + 1);
        const cur = h[cursor];
        const sameUser = cur && cur.uid === uid;
        base.push({
          uid,
          path,
          sessionId: sameUser ? cur.sessionId : 0,
          parentPage: sameUser ? cur.parentPage : 0,
        });
        return base;
      });
      setCursor((c) => c + 1);
    },
    [cursor],
  );

  const goBack = () => cursor > 0 && setCursor((c) => c - 1);
  const goForward = () => cursor < history.length - 1 && setCursor((c) => c + 1);

  // applyAsync replaces the segments belonging to one --section id=X-- region
  // with the reply's segments (tagged so a later update can replace them too).
  const applyAsync = useCallback((targetId: string, replySegs: BisonrelayPageSegment[]) => {
    setSegments((segs) => {
      const tagged = replySegs.map((s) => ({ ...s, section_id: targetId }));
      const firstIdx = segs.findIndex((s) => s.section_id === targetId);
      if (firstIdx < 0) return segs; // section not present; ignore
      const before = segs.slice(0, firstIdx).filter((s) => s.section_id !== targetId);
      const after = segs.slice(firstIdx).filter((s) => s.section_id !== targetId);
      return [...before, ...tagged, ...after];
    });
  }, []);

  const submitForm = useCallback(
    async (
      actionPath: string[],
      formData: unknown,
      fieldTypes: Record<string, string>,
      asyncTargetId: string,
    ): Promise<string | null> => {
      const cur = history[cursor];
      // Bound to the page shown now, without cancelling other forms on it.
      const onPage = pageReq.current();
      try {
        const res = await fetchBisonrelayPage({
          uid: cur.uid,
          path: actionPath,
          session_id: cur.sessionId || undefined,
          parent_page: cur.parentPage || undefined,
          data: formData,
          field_types: fieldTypes,
          async_target_id: asyncTargetId || undefined,
        });
        if (!onPage()) return null;
        // A non-200 reply (e.g. a static host can't process the action, or a
        // dynamic host rejected it) carries no usable content; report it back
        // to the form so the feedback appears where the user clicked, instead
        // of blanking the page or wiping the target section.
        if (res.status !== 200) {
          return `Form action failed: page returned status ${res.status}.`;
        }
        if (asyncTargetId) {
          applyAsync(asyncTargetId, res.segments ?? []);
        } else {
          setPage(res);
          setSegments(res.segments ?? []);
          setHistory((h) =>
            h.map((t, i) =>
              i === cursor
                ? {
                    ...t,
                    path: actionPath,
                    sessionId: res.session_id || t.sessionId,
                    parentPage: res.page_id || t.parentPage,
                  }
                : t,
            ),
          );
        }
        return null;
      } catch (e: any) {
        return apiError(e, 'Form submit failed');
      }
    },
    [history, cursor, applyAsync, pageReq],
  );

  const title = current ? `${shortUid(current.uid, ownId)} / ${current.path.join('/')}` : '';

  return (
    <div className="relative space-y-3">
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          onClick={goBack}
          disabled={cursor === 0}
          className="p-1.5 rounded-md text-muted-foreground hover:text-foreground hover:bg-muted/30 disabled:opacity-30"
          title="Back"
        >
          <ArrowLeft className="h-4 w-4" />
        </button>
        <button
          type="button"
          onClick={goForward}
          disabled={cursor >= history.length - 1}
          className="p-1.5 rounded-md text-muted-foreground hover:text-foreground hover:bg-muted/30 disabled:opacity-30"
          title="Forward"
        >
          <ArrowRight className="h-4 w-4" />
        </button>
        <button
          type="button"
          onClick={() => load(history[cursor])}
          className="p-1.5 rounded-md text-muted-foreground hover:text-foreground hover:bg-muted/30"
          title="Reload"
        >
          <RefreshCw className="h-4 w-4" />
        </button>
        <div
          className="flex-1 min-w-0 truncate font-mono text-xs text-muted-foreground"
          title={title}
        >
          {title}
        </div>
        {current && current.uid !== ownId && (
          <BisonrelayUserBar
            uid={current.uid}
            contact={peerContact}
            contacts={contacts}
            onContactsChanged={refreshContacts}
            className="shrink-0"
          />
        )}
      </div>

      {err && (
        <div className="rounded-md border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-sm text-rose-300">
          {err}
        </div>
      )}

      <div className="rounded-xl border border-border/50 bg-gradient-card p-5 min-h-[8rem]">
        {loading ? (
          <div className="text-sm text-muted-foreground">Loading page…</div>
        ) : page && page.status === 200 ? (
          <PageSegments
            segments={segments}
            currentUid={current.uid}
            onNavigate={navigate}
            onSubmitForm={submitForm}
          />
        ) : !err ? (
          <div className="text-sm text-muted-foreground">Nothing to show.</div>
        ) : null}
      </div>
    </div>
  );
};

const shortUid = (uid: string, ownId: string): string => {
  if (uid && uid === ownId) return 'me';
  return uid ? `${shorten(uid)}` : '';
};

// LNPAY_RE matches an lnpay://<bolt11> link in a rendered text segment, either
// alone in its own paragraph (the common storefront case: `<p>lnpay://ln...</p>`)
// or inline. goldmark (GFM) does not autolink the lnpay: scheme, so the URL
// survives as plain text in the segment HTML and this split is safe.
const LNPAY_RE = /<p>\s*lnpay:\/\/(ln[a-z0-9]{15,})\s*<\/p>|lnpay:\/\/(ln[a-z0-9]{15,})/gi;

// renderTextWithPayChips renders a text segment's HTML, replacing any lnpay://
// invoice with an interactive LnPayChip (matching bruig/brclient) and rendering
// the surrounding HTML as prose. Falls back to plain prose when there is none.
const renderTextWithPayChips = (html: string, key: number): JSX.Element => {
  LNPAY_RE.lastIndex = 0;
  if (!LNPAY_RE.test(html)) {
    return <div key={key} className={BR_PROSE_CLASSES} dangerouslySetInnerHTML={{ __html: html }} />;
  }
  const parts: JSX.Element[] = [];
  let last = 0;
  let idx = 0;
  let m: RegExpExecArray | null;
  LNPAY_RE.lastIndex = 0;
  while ((m = LNPAY_RE.exec(html)) !== null) {
    const before = html.slice(last, m.index);
    if (before.trim()) {
      parts.push(
        <div key={`${key}-t${idx}`} className={BR_PROSE_CLASSES} dangerouslySetInnerHTML={{ __html: before }} />,
      );
    }
    parts.push(<LnPayChip key={`${key}-p${idx}`} invoice={m[1] || m[2]} />);
    last = m.index + m[0].length;
    idx += 1;
  }
  const after = html.slice(last);
  if (after.trim()) {
    parts.push(
      <div key={`${key}-t${idx}`} className={BR_PROSE_CLASSES} dangerouslySetInnerHTML={{ __html: after }} />,
    );
  }
  return <div key={key}>{parts}</div>;
};

// PageSegments renders the structured page and intercepts in-app links.
const PageSegments = ({
  segments,
  currentUid,
  onNavigate,
  onSubmitForm,
}: {
  segments: BisonrelayPageSegment[];
  currentUid: string;
  onNavigate: (uid: string, path: string[]) => void;
  onSubmitForm: (
    actionPath: string[],
    data: unknown,
    fieldTypes: Record<string, string>,
    asyncTargetId: string,
  ) => Promise<string | null>;
}) => {
  const [viewer, setViewer] = useState<ViewerImage | null>(null);
  // Intercept clicks on br:// and relative links so they navigate in-app
  // rather than reloading the dashboard. Fully-qualified http(s) links keep
  // their default (open in a new tab via the renderer's target=_blank).
  const onClick = (e: MouseEvent<HTMLDivElement>) => {
    const anchor = (e.target as HTMLElement).closest('a');
    if (!anchor) return;
    const href = anchor.getAttribute('href') || '';
    // Leave the browser to handle external links, mail, and embed download
    // links (data:/blob: URIs carry a download attr); only in-app page links
    // (relative or br://) are intercepted below.
    if (
      /^https?:\/\//i.test(href) ||
      href.startsWith('mailto:') ||
      href.startsWith('data:') ||
      href.startsWith('blob:') ||
      anchor.hasAttribute('download')
    )
      return;
    e.preventDefault();
    if (href.startsWith('#pages/visit/')) {
      const v = parseHash(href);
      if (v.kind === 'visit') onNavigate(v.uid, v.path);
      return;
    }
    const resolved = resolvePageLink(href, currentUid);
    if (resolved) onNavigate(resolved.uid, resolved.path);
  };

  // renderSegment renders one non-grid segment (text, image/file embed, form).
  const renderSegment = (seg: BisonrelayPageSegment, i: number) => {
    if (seg.kind === 'text' && seg.html) {
      return renderTextWithPayChips(rewritePageLinks(seg.html, currentUid), i);
    }
    if (seg.kind === 'embed') {
      return (
        <EmbedRenderer
          key={i}
          embed={toEmbedSegment(seg)}
          wide
          openViewer={(src, name, mime) => setViewer({ src, name, mime })}
          downloadUid={currentUid}
        />
      );
    }
    if (seg.kind === 'form' && seg.fields) {
      return <PageForm key={i} fields={seg.fields} onSubmit={onSubmitForm} />;
    }
    return null;
  };

  // renderGridRun lays a contiguous run of grid-tagged segments out in columns:
  // each image embed pairs with its immediately-following text segment to form a
  // card (cover on top, caption below); a lone text segment spans the full width.
  const renderGridRun = (run: BisonrelayPageSegment[], key: number) => {
    const cells: ReactNode[] = [];
    for (let j = 0; j < run.length; j++) {
      const seg = run[j];
      const isImage = seg.kind === 'embed' && !!seg.data_b64 && isImageMime(seg.mime);
      if (isImage) {
        const next = run[j + 1];
        const caption = next && next.kind === 'text' ? next : null;
        if (caption) j++;
        cells.push(
          <div key={j} className="flex flex-col gap-2">
            {renderSegment(seg, j)}
            {caption && (
              <div className={BR_PROSE_CLASSES} dangerouslySetInnerHTML={{ __html: rewritePageLinks(caption.html || '', currentUid) }} />
            )}
          </div>,
        );
        continue;
      }
      // A non-paired segment (e.g. a heading inside the grid) spans all columns.
      cells.push(
        <div key={j} className="col-span-full">
          {renderSegment(seg, j)}
        </div>,
      );
    }
    return (
      <div key={`grid-${key}`} className="grid grid-cols-2 sm:grid-cols-3 gap-3">
        {cells}
      </div>
    );
  };

  // renderGrid2Run lays a grid2 run out as a one-per-row blog feed of cards that
  // mirror the posts feed: a gradient panel with a full-width hero image on top
  // and the caption (title + full intro) below. Each image embed pairs with its
  // following text; a lone text segment renders inline.
  const renderGrid2Run = (run: BisonrelayPageSegment[], key: number) => {
    const rows: ReactNode[] = [];
    for (let j = 0; j < run.length; j++) {
      const seg = run[j];
      const isImage = seg.kind === 'embed' && !!seg.data_b64 && isImageMime(seg.mime);
      if (isImage) {
        const next = run[j + 1];
        const caption = next && next.kind === 'text' ? next : null;
        if (caption) j++;
        const src = `data:${seg.mime};base64,${seg.data_b64}`;
        rows.push(
          <article
            key={j}
            className="rounded-xl bg-gradient-card border border-border/50 overflow-hidden transition-colors hover:border-primary/30"
          >
            <img src={src} alt={seg.alt || ''} loading="lazy" className="block w-full max-h-56 object-cover" />
            {caption && (
              <div
                className={`${BR_PROSE_CLASSES} p-4`}
                dangerouslySetInnerHTML={{ __html: rewritePageLinks(caption.html || '', currentUid) }}
              />
            )}
          </article>,
        );
        continue;
      }
      rows.push(<div key={j}>{renderSegment(seg, j)}</div>);
    }
    return (
      <div key={`grid2-${key}`} className="space-y-4">
        {rows}
      </div>
    );
  };

  // Walk segments, batching contiguous grid/grid2 runs into their containers and
  // rendering everything else inline (unchanged from the flat layout).
  const blocks: ReactNode[] = [];
  for (let i = 0; i < segments.length; i++) {
    if (segments[i].grid2) {
      const start = i;
      const run: BisonrelayPageSegment[] = [];
      while (i < segments.length && segments[i].grid2) {
        run.push(segments[i]);
        i++;
      }
      i--;
      blocks.push(renderGrid2Run(run, start));
      continue;
    }
    if (segments[i].grid) {
      const start = i;
      const run: BisonrelayPageSegment[] = [];
      while (i < segments.length && segments[i].grid) {
        run.push(segments[i]);
        i++;
      }
      i--;
      blocks.push(renderGridRun(run, start));
      continue;
    }
    blocks.push(renderSegment(segments[i], i));
  }

  return (
    <div
      className="space-y-3 font-mono [&_p]:!leading-none [&_li]:!leading-none [&_pre]:!leading-none [&_pre>code]:!leading-none"
      onClick={onClick}
    >
      {blocks}
      {viewer && <ImageViewerModal image={viewer} onClose={() => setViewer(null)} />}
    </div>
  );
};

// resolvePageLink turns a markdown href into a (uid, path) navigation target.
// br://UID/seg/seg -> that user's page; a relative href -> the current user's
// page at that absolute path (matches bruig's launchUrlAwait behaviour).
// rewritePageLinks points every in-app link of a page at the dashboard's own
// hash route, so a link opened in a new tab shows the same page and can never
// resolve to another dashboard path. External and mail links stay as they are.
export const rewritePageLinks = (html: string, currentUid: string): string => {
  if (!html.includes('<a')) return html;
  const doc = new DOMParser().parseFromString(html, 'text/html');
  doc.querySelectorAll('a[href]').forEach((a) => {
    const href = a.getAttribute('href') || '';
    if (/^https?:\/\//i.test(href) || href.startsWith('mailto:')) return;
    const target = resolvePageLink(href, currentUid);
    if (!target) {
      a.removeAttribute('href');
      return;
    }
    a.setAttribute('href', `#pages/visit/${[target.uid, ...target.path].map(encodeURIComponent).join('/')}`);
  });
  return doc.body.innerHTML;
};

export const resolvePageLink = (href: string, currentUid: string): { uid: string; path: string[] } | null => {
  if (!href) return null;
  if (href.startsWith('br://')) {
    const rest = href.slice('br://'.length);
    const segs = decodeSegments(rest.split('/').filter(Boolean));
    if (!segs) return null;
    const uid = segs.shift() ?? '';
    if (!uid) return null;
    return { uid, path: segs.length ? segs : ['index.md'] };
  }
  const segs = decodeSegments(href.split('/').filter(Boolean));
  if (!segs) return null;
  // A bare "/" (or empty) targets the host's index, matching bruig.
  return { uid: currentUid, path: segs.length ? segs : ['index.md'] };
};

const PageForm = ({
  fields,
  onSubmit,
}: {
  fields: BisonrelayPageFormField[];
  onSubmit: (
    actionPath: string[],
    data: unknown,
    fieldTypes: Record<string, string>,
    asyncTargetId: string,
  ) => Promise<string | null>;
}) => {
  const initial = useMemo(() => {
    const m: Record<string, string> = {};
    for (const f of fields) {
      if (f.name) m[f.name] = f.value ?? '';
    }
    return m;
  }, [fields]);
  const [values, setValues] = useState<Record<string, string>>(initial);
  const valuesRef = useRef(values);
  valuesRef.current = values;
  const [fieldErrs, setFieldErrs] = useState<Record<string, string>>({});
  const [submitErr, setSubmitErr] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    setValues(initial);
    setFieldErrs({});
    setSubmitErr(null);
  }, [initial]);

  const action = fields.find((f) => f.type === 'action')?.value ?? '';
  const asyncTarget = fields.find((f) => f.type === 'asynctarget')?.value ?? '';
  const submitField = fields.find((f) => f.type === 'submit');

  // checkFields mirrors bruig's FormField validator (forms.dart): a field is
  // checked only when it carries a regexp, and the value must match it or the
  // field's regexpstr is shown. Authors mark a field required with regexp=".+".
  // The page chooses the pattern, so the backend runs it with Go's regexp; a
  // pattern that cannot be checked is no constraint, as a malformed one is.
  const checkFields = async (
    items: { f: BisonrelayPageFormField; value: string }[],
  ): Promise<Record<string, string>> => {
    const checked = items.filter(({ f }) => f.name && f.regexp);
    if (checked.length === 0) return {};
    let valid: boolean[];
    try {
      valid = await checkBisonrelayPageFields(checked.map(({ f, value }) => ({ pattern: f.regexp as string, value })));
    } catch {
      return {};
    }
    const errs: Record<string, string> = {};
    checked.forEach(({ f }, i) => {
      if (valid[i] === false) errs[f.name as string] = f.regexpstr || 'Invalid value';
    });
    return errs;
  };

  const handleSubmit = async (e: FormEvent) => {
    e.preventDefault();
    if (!action || submitting) return;
    const data: Record<string, unknown> = {};
    const fieldTypes: Record<string, string> = {};
    const toCheck: { f: BisonrelayPageFormField; value: string }[] = [];
    for (const f of fields) {
      if (!f.name) continue;
      const v = f.type === 'hidden' ? (f.value ?? '') : (values[f.name] ?? f.value ?? '');
      // Mirror bruig (forms.dart): an intinput is sent as a JSON number, every
      // other field as a string, so the host unmarshals it into the matching Go
      // type (e.g. addToCart's qty uint32) instead of rejecting a quoted number.
      if (f.type === 'intinput') {
        const n = parseInt(v, 10);
        data[f.name] = Number.isFinite(n) ? n : 0;
      } else {
        data[f.name] = v;
      }
      fieldTypes[f.name] = f.type;
      if (f.type === 'txtinput' || f.type === 'intinput') toCheck.push({ f, value: v });
    }
    setSubmitting(true);
    const errs = await checkFields(toCheck);
    if (Object.keys(errs).length > 0) {
      setSubmitting(false);
      setFieldErrs(errs);
      return;
    }
    setFieldErrs({});
    const actionPath = decodeSegments(action.split('/').filter(Boolean));
    if (!actionPath) {
      setSubmitting(false);
      setSubmitErr("This form's action is not a valid path.");
      return;
    }
    // simplestore's order add-comment handler is the lone form that expects a
    // bare JSON value rather than a name-keyed object; send the single field's
    // value directly so it unmarshals (matches handleOrderAddComment).
    let payload: unknown = data;
    if (actionPath[0] === 'orderaddcomment') {
      const only = fields.find(
        (f) => f.name && (f.type === 'txtinput' || f.type === 'intinput'),
      );
      const onlyName = only?.name;
      payload = onlyName ? data[onlyName] ?? '' : '';
    }
    setSubmitErr(null);
    setSubmitting(true);
    const err = await onSubmit(actionPath, payload, fieldTypes, asyncTarget);
    setSubmitting(false);
    setSubmitErr(err);
  };

  return (
    <form onSubmit={handleSubmit} className="space-y-3 rounded-lg border border-border/50 bg-background/40 p-4">
      {fields.map((f, i) => {
        if (f.type === 'txtinput' || f.type === 'intinput') {
          const fieldErr = f.name ? fieldErrs[f.name] : undefined;
          return (
            <label key={i} className="block">
              {f.label && <span className="text-xs text-muted-foreground">{f.label}</span>}
              <input
                type={f.type === 'intinput' ? 'number' : 'text'}
                value={f.name ? (values[f.name] ?? f.value ?? '') : ''}
                placeholder={f.hint}
                aria-invalid={!!fieldErr}
                onChange={(e) => {
                  if (!f.name) return;
                  const v = e.target.value;
                  setValues((prev) => ({ ...prev, [f.name as string]: v }));
                  // Clear the field's error once the new value passes, so the
                  // message disappears as the user corrects it.
                  if (fieldErr) {
                    const name = f.name;
                    void checkFields([{ f, value: v }]).then((errs) => {
                      if (errs[name] || valuesRef.current[name] !== v) return;
                      setFieldErrs((prev) => {
                        const next = { ...prev };
                        delete next[name];
                        return next;
                      });
                    });
                  }
                }}
                className={`mt-1 w-full rounded-md border bg-background px-3 py-1.5 text-sm ${
                  fieldErr ? 'border-rose-500/60' : 'border-border'
                }`}
              />
              {fieldErr && <span className="mt-1 block text-xs text-rose-300">{fieldErr}</span>}
            </label>
          );
        }
        return null;
      })}
      <button
        type="submit"
        disabled={!action || submitting}
        className="px-4 py-1.5 rounded-md bg-primary/20 text-primary text-sm font-semibold hover:bg-primary/30 disabled:opacity-50 transition-colors"
      >
        {submitting ? 'Submitting…' : submitField?.label || 'Submit'}
      </button>
      {submitErr && <div className="text-xs text-rose-300">{submitErr}</div>}
    </form>
  );
};
