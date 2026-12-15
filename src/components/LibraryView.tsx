import { lazy, Suspense, useState, useEffect, useRef } from "react";
import type { Book, User } from "../types";
import { startPurchase, verifyPurchase, fetchBooks, fetchLibraryItem, createBook, libraryFileURL } from "../api/socialClient";

const LibraryPDF = lazy(() => import("./LibraryPDF"));

interface LibraryViewProps {
  currentUser: User;
  onSignIn: () => void;
}

const money = (kobo = 0) => "₦" + (kobo / 100).toLocaleString("en-NG");
const shelves = [["", "Browse all"], ["paid", "Bookstore"], ["free", "Free library"], ["purchased", "My purchases"], ["seller", "My listings"]];
const action = "rounded-lg bg-red-800 px-4 py-2 text-sm font-semibold text-white hover:bg-red-700 disabled:opacity-60";

export default function LibraryView({ currentUser, onSignIn }: LibraryViewProps) {
  const [books, setBooks] = useState<Book[]>([]);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState<string | null>(null);
  const [searchQuery, setSearchQuery] = useState("");
  const [kindFilter, setKindFilter] = useState("");
  const [showUploadModal, setShowUploadModal] = useState(false);
  const [viewingBook, setViewingBook] = useState<Book | null>(null);

  // Form state
  const [title, setTitle] = useState("");
  const [author, setAuthor] = useState("");
  const [description, setDescription] = useState("");
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [license, setLicense] = useState("CC-BY-4.0");
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [readerLoading, setReaderLoading] = useState(false);
  const [readerError, setReaderError] = useState<string | null>(null);

  const guest = currentUser.id === "guest";
  const [shelf, setShelf] = useState("");
  const [page, setPage] = useState(1);
  const [pages, setPages] = useState(1);
  const [revision, refresh] = useState(0);
  const [fee, setFee] = useState(0);
  const [linked, setLinked] = useState(false);
  const [price, setPrice] = useState("");
  const [sample, setSample] = useState("");
  const [rights, setRights] = useState(false);
  const [selling, setSelling] = useState(false);
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [reference, setReference] = useState(() => new URLSearchParams(location.search).get("reference") || "");
  const [attempt, retry] = useState(0);

  function switchShelf(next: string) {
    setShelf(next); setSearchQuery(""); setKindFilter(""); setPage(1); refresh(n => n + 1);
  }

  useEffect(() => {
    if (!reference.startsWith("book-") || guest) return;
    let active = true;
    setNotice("Checking your payment…");
    verifyPurchase(reference).then(({state}) => {
      if (!active) return;
      if (state === "pending") { setNotice("Payment pending. Check again before paying."); return; }
      const url = new URL(location.href);
      url.searchParams.delete("reference"); url.searchParams.delete("trxref");
      history.replaceState(history.state, "", url);
      setReference("");
      setNotice(state === "paid" ? "Payment confirmed. Your book is ready." : "Payment did not complete or was reversed.");
      if (state === "paid") switchShelf("purchased");
    }).catch(err => { if (active) setNotice(err.message); });
    return () => { active = false; };
  }, [reference, guest, attempt]);

  async function buy(book: Book) {
    if (guest) { closeReader(); onSignIn(); return; }
    setBusy(true); setReaderError(null);
    try {
      const result = await startPurchase(book.id);
      if (result.state === "paid") { closeReader(); switchShelf("purchased"); return; }
      if (new URL(result.url).origin !== "https://checkout.paystack.com") throw new Error("Invalid payment link.");
      location.assign(result.url);
    } catch (err) { setReaderError(err instanceof Error ? err.message : "Checkout failed."); }
    finally { setBusy(false); }
  }

  const readerRequest = useRef(0);
  function closeReader() { readerRequest.current++; setViewingBook(null); }

  const openBook = async (book: Book) => {
    const attempt = ++readerRequest.current;
    setViewingBook(book);
    setReaderError(null);
    setReaderLoading(true);
    try {
      const detail = await fetchLibraryItem(book.id);
      if (attempt === readerRequest.current) setViewingBook(detail);
    } catch (err) {
      if (attempt === readerRequest.current) setReaderError(err instanceof Error ? err.message : "Could not open this document.");
    } finally {
      if (attempt === readerRequest.current) setReaderLoading(false);
    }
  };

  useEffect(() => {
    let active = true;
    setLoading(true); setLoadError(null);
    const timer = setTimeout(() => {
      fetchBooks(searchQuery, kindFilter, shelf, page).then(data => {
        if (active) { setFee(data.fee); setLinked(data.linked); setBooks(data.books); setPages(data.pages); }
      }).catch(err => { if (active) setLoadError(err.message); })
        .finally(() => { if (active) setLoading(false); });
    }, 200);
    return () => { active = false; clearTimeout(timer); };
  }, [searchQuery, kindFilter, shelf, page, revision]);

  const handleUpload = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!title.trim() || !author.trim()) return;

    setUploading(true);
    setError(null);
    try {
      await createBook({
        title: title.trim(),
        author: author.trim(),
        description: description.trim(),
        book_file: selectedFile || undefined,
        license: selling ? "all-rights-reserved" : license,
        price_kobo: selling ? Number(price) * 100 : 0,
        sample_text: sample.trim(), rights,
      });
      switchShelf("seller");
      setPrice(""); setSample(""); setRights(false); setSelling(false);
      setNotice("Upload complete. Check My listings for publication status.");
      setTitle("");
      setAuthor("");
      setDescription("");
      setSelectedFile(null);
      setLicense("CC-BY-4.0");
      setShowUploadModal(false);
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : "Failed to catalog manuscript");
    } finally {
      setUploading(false);
    }
  };

  return (
    <div className="mx-auto w-full max-w-6xl px-4 space-y-8">
      {/* Header Banner */}
      <div className="card-glow flex flex-col sm:flex-row items-start sm:items-center justify-between gap-4 rounded-xl border border-red-900/40 bg-neutral-950 p-6 shadow-xl">
        <div>
          <span className="text-[11px] font-bold uppercase tracking-widest text-red-500">
            Idoma Bookstore
          </span>
          <h2 className="font-heading text-2xl font-bold text-red-100">
            Idoma E-Library & Manuscript Store
          </h2>
          <p className="mt-1 text-xs text-red-400 max-w-lg">
            Explore Idoma writing, read free resources or sell a digital edition of your own.
          </p>
        </div>
        {currentUser.id !== "guest" ? (
          <button
            onClick={() => setShowUploadModal(true)}
            className="flex items-center gap-2 rounded-lg bg-red-800 px-4 py-2 text-xs font-semibold uppercase tracking-wider text-red-100 shadow hover:bg-red-700 active:scale-95"
          >
            <svg className="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor">
              <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-8l-4-4m0 0L8 8m4-4v12" />
            </svg>
            Publish or sell
          </button>
        ) : (
          <button className={action} onClick={onSignIn}>Sign in to sell</button>
        )}
      </div>

      <nav aria-label="Bookshelves" className="flex flex-wrap gap-2">
        {shelves.map(([key,label]) => <button key={key} aria-pressed={shelf === key}
          onClick={() => guest && ["seller","purchased"].includes(key) ? onSignIn() : switchShelf(key)}
          className={shelf === key ? action : "rounded-lg border border-neutral-700 px-3 py-2 text-sm text-neutral-200"}>{label}</button>)}
      </nav>
      {(notice || reference.startsWith("book-")) && <div role="status" className="rounded-lg bg-neutral-900 p-4 text-red-100">
        {notice}
        {reference.startsWith("book-") && <button className={action} onClick={() => guest ? onSignIn() : retry(n => n + 1)}>{guest ? "Sign in to confirm payment" : "Check payment"}</button>}
      </div>}
      {shelf === "seller" && <p className="break-all text-sm text-neutral-300">Seller ID {currentUser.id}. Earnings show your share of verified sales before settlement. {linked ? "Payout account linked." : "Contact Idlang to link your payout account."}</p>}
      <div className="flex flex-col gap-3 sm:flex-row">
        <label className="sr-only" htmlFor="library-search">Search the archive</label>
        <input id="library-search" value={searchQuery} onChange={(event) => {setSearchQuery(event.target.value); setPage(1);}} placeholder="Search titles, authors, or descriptions…" className="min-w-0 flex-1 rounded-lg border border-red-900/50 bg-neutral-950 px-4 py-3 text-sm text-red-100 placeholder-neutral-500" />
        <label className="sr-only" htmlFor="library-kind">Filter by resource type</label>
        <select id="library-kind" value={kindFilter} onChange={(event) => {setKindFilter(event.target.value); setPage(1);}} className="rounded-lg border border-red-900/50 bg-neutral-950 px-3 py-3 text-sm text-red-200">
          <option value="">All resource types</option><option value="book">Books</option><option value="manuscript">Manuscripts</option><option value="audio">Audio</option><option value="dictionary">Dictionaries</option><option value="lesson">Lessons</option>
        </select>
      </div>

      {/* Grid of Books */}
      {loading ? (
        <div className="flex flex-col items-center justify-center py-20 text-center">
          <div className="h-8 w-8 animate-spin rounded-full border-2 border-red-600 border-t-transparent" />
          <p className="mt-3 text-xs text-red-400">Loading cataloged texts...</p>
        </div>
      ) : loadError ? (
        <div role="alert" className="rounded-xl border border-red-700 bg-red-950/40 p-8 text-center"><p className="text-sm text-red-200">{loadError}</p><button onClick={() => refresh(n => n + 1)} className="mt-3 rounded-lg border border-red-700 px-4 py-2 text-xs text-red-100">Retry</button></div>
      ) : books.length === 0 ? (
        <div className="rounded-xl border border-red-900/30 bg-neutral-950 p-12 text-center text-red-400">
          <p className="text-sm">No titles here yet. Try another shelf or search.</p>
        </div>
      ) : (
        <div className="grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6">
          {books.map((book) => (
            <div
              key={book.id}
              className="card-glow flex flex-col justify-between rounded-xl border border-red-900/40 bg-neutral-950 p-5 shadow transition-all hover:border-red-700 hover:scale-[1.01]"
            >
              <div>
                <div className="flex items-start justify-between gap-2">
                  <span className="rounded bg-red-950/70 border border-red-900 px-2 py-0.5 text-[10px] font-semibold text-red-400">
                    {book.status === "draft" ? "Awaiting review" : book.status === "rejected" ? "Rejected" : book.owned ? "Purchased" : book.price_kobo ? money(book.price_kobo) : "Free"}
                  </span>
                  <span className="text-[10px] text-neutral-500">
                    {book.created_at ? new Date(book.created_at).toLocaleDateString() : "Archived"}
                  </span>
                </div>

                <h3 className="mt-3 font-heading text-base font-bold text-red-100 break-words line-clamp-2">
                  {book.title}
                </h3>
                <p className="mt-1 text-xs font-medium text-red-400">
                  By {book.author}
                </p>

                <p className="mt-3 text-xs leading-relaxed text-neutral-300 break-words line-clamp-3">
                  {book.description || "Idlang digital edition"}
                </p>
              </div>

              {/* Action Buttons */}
              <div className="mt-6 flex flex-wrap gap-2 items-center justify-between border-t border-red-900/20 pt-4">
                <span className="text-[11px] text-neutral-500">
                  {shelf === "seller" && book.price_kobo ? <>{book.sales || 0} sold<br/>{money(book.earnings_kobo)} earned</> : book.kind || "Book"}
                </span>

                <div className="flex items-center gap-2">
                  <button
                    onClick={() => openBook(book)}
                    className="rounded border border-red-900/60 bg-neutral-900 px-3 py-1.5 text-xs font-semibold text-red-300 hover:bg-red-900/40"
                  >
                    {book.locked ? "Preview & buy" : "Read"}
                  </button>
                  {(book.has_file || book.file_url) && (
                    <a
                      href={libraryFileURL(book)}
                      className="flex items-center gap-1 rounded bg-red-900 px-3 py-1.5 text-xs font-semibold text-red-100 hover:bg-red-800"
                    >
                      <svg className="h-3.5 w-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor">
                        <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4" />
                      </svg>
                      Download
                    </a>
                  )}
                </div>
              </div>
            </div>
          ))}
        </div>
      )}

      {pages > 1 && <div className="flex items-center justify-between text-red-100">
        <button className={action} disabled={page === 1} onClick={() => setPage(page-1)}>Previous</button>
        {page} / {pages}
        <button className={action} disabled={page >= pages} onClick={() => setPage(page+1)}>Next</button>
      </div>}
      {/* Reader Modal */}
      {viewingBook && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 backdrop-blur-sm p-4">
          <div className="card-glow max-h-[85vh] w-full max-w-2xl overflow-y-auto rounded-xl border border-red-900/60 bg-neutral-950 p-6 text-red-100 shadow-2xl">
            <div className="flex items-center justify-between border-b border-red-900/40 pb-3">
              <div>
                <span className="text-[10px] font-bold uppercase tracking-widest text-red-500">
                  Manuscript Reader
                </span>
                <h3 className="font-heading text-lg font-bold text-red-100">
                  {viewingBook.title}
                </h3>
                <p className="text-xs text-red-400">Author: {viewingBook.author}</p>
              </div>
              <button
                onClick={closeReader}
                className="rounded p-1 text-neutral-400 hover:text-red-300"
              >
                ✕
              </button>
            </div>

            <div className="my-6 min-h-32 rounded-lg border border-red-950 bg-black/70 p-5 font-serif text-sm leading-relaxed text-red-200 whitespace-pre-wrap">
              {readerLoading ? "Opening document…" : readerError ? readerError :
                viewingBook.locked ? <><strong>Free sample</strong><p className="mt-3 break-words">{viewingBook.sample_text}</p></> :
                viewingBook.mime === "application/pdf" ? <Suspense fallback={<p>Opening PDF…</p>}><LibraryPDF key={viewingBook.id} title={viewingBook.title} url={libraryFileURL(viewingBook, true)} /></Suspense> :
                viewingBook.mime?.startsWith("image/") ? <img src={libraryFileURL(viewingBook, true)} alt={viewingBook.title} className="max-w-full" /> :
                viewingBook.mime?.startsWith("audio/") ? <audio controls src={libraryFileURL(viewingBook, true)} /> :
                viewingBook.mime?.startsWith("text/plain") && viewingBook.has_file ? <iframe title={viewingBook.title} src={libraryFileURL(viewingBook, true)} className="h-[55vh] w-full bg-white" /> :
                viewingBook.content_text || "A text preview is unavailable for this document."}
            </div>

            <div className="flex flex-wrap justify-end items-center gap-4 border-t border-red-900/30 pt-4">
              {viewingBook.locked && <button disabled={busy || readerLoading} className={action} onClick={() => buy(viewingBook)}>
                {guest ? "Sign in to buy" : busy ? "Opening checkout…" : "Buy for " + money(viewingBook.price_kobo)}
              </button>}
              {viewingBook.has_file && <a className="underline" href={libraryFileURL(viewingBook)}>Download original</a>}
              <button
                onClick={closeReader}
                className="rounded-lg bg-red-900/60 border border-red-800 px-4 py-1.5 text-xs font-semibold text-red-200 hover:bg-red-800"
              >
                Close Viewer
              </button>
            </div>
          </div>
        </div>
      )}

      {/* Upload Book Modal */}
      {showUploadModal && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/80 backdrop-blur-sm p-4">
          <div className="card-glow max-h-[88vh] overflow-y-auto w-full max-w-lg rounded-xl border border-red-900/60 bg-neutral-950 p-6 text-red-100 shadow-2xl">
            <div className="flex items-center justify-between border-b border-red-900/40 pb-3">
              <h3 className="font-heading text-lg font-bold text-red-100">
                Publish on Idlang
              </h3>
              <button
                onClick={() => { setShowUploadModal(false); setSelectedFile(null); setRights(false); }}
                className="text-neutral-400 hover:text-red-300"
              >
                ✕
              </button>
            </div>

            <form onSubmit={handleUpload} className="mt-4 space-y-4">
              <label className="flex items-center gap-2 font-semibold"><input type="checkbox" checked={selling} onChange={e => setSelling(e.target.checked)} />Sell this digital book</label>
              {selling && <fieldset className="space-y-3 rounded-lg bg-black p-4 text-sm">
                <label className="block">Price in naira
                  <input className="mt-1 block w-full rounded bg-neutral-900 p-3" type="number" min={100} max={1000000} required value={price} onChange={e => setPrice(e.target.value)}/>
                </label>
                <label className="block">Free sample for readers
                  <textarea className="mt-1 block w-full rounded bg-neutral-900 p-3" rows={4} required maxLength={3000} value={sample} onChange={e => setSample(e.target.value)}/>
                </label>
                <label className="block"><input type="checkbox" required checked={rights} onChange={e => setRights(e.target.checked)}/> I hold the rights to sell this book.</label>
                {fee > 0 && <p>Idlang fee {fee}%. Your share is {100-fee}%{Number(price) >= 100 ? " (" + money(Number(price)*(100-fee)) + " per sale)" : ""}.</p>}
                <p>All rights reserved. Idlang reviews paid books and confirms your payout account and fees before publication. Buyers can download the book.</p>
              </fieldset>}
              {error && (
                <div className="rounded border border-red-800 bg-red-950/40 p-2 text-xs text-red-400">
                  {error}
                </div>
              )}

              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-red-400 mb-1">
                  Document Title
                </label>
                <input
                  type="text"
                  required
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="e.g., Central Idoma Phonics Compendium"
                  className="w-full rounded-lg border border-red-900/50 bg-neutral-900 px-3 py-2 text-xs text-red-100 placeholder-neutral-500 focus:border-red-500 focus:outline-none"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-red-400 mb-1">
                  Author / Organization
                </label>
                <input
                  type="text"
                  required
                  value={author}
                  onChange={(e) => setAuthor(e.target.value)}
                  placeholder="e.g., Elder Ada Agada or Heritage Institute"
                  className="w-full rounded-lg border border-red-900/50 bg-neutral-900 px-3 py-2 text-xs text-red-100 placeholder-neutral-500 focus:border-red-500 focus:outline-none"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-red-400 mb-1">
                  Abstract / Linguistic Description
                </label>
                <textarea
                  rows={3}
                  required={selling} value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  placeholder="Brief summary of dialect coverage, tonal notations, and historical era..."
                  className="w-full rounded-lg border border-red-900/50 bg-neutral-900 p-3 text-xs text-red-100 placeholder-neutral-500 focus:border-red-500 focus:outline-none"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-red-400 mb-1">Document file (25 MB maximum)</label>
                <input
                  type="file"
                  required
                  accept={selling ? ".pdf,.epub,.txt" : ".pdf,.epub,.txt,.mp3,.ogg,.wav,.m4a,.jpg,.jpeg,.png,.webp"}
                  onChange={(e) => setSelectedFile(e.target.files?.[0] || null)}
                  className="w-full rounded-lg border border-red-900/50 bg-neutral-900 px-3 py-2 text-xs text-red-100 file:mr-3 file:rounded file:border-0 file:bg-red-900 file:px-3 file:py-1 file:text-red-100"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-red-400 mb-1">Usage license</label>
                <select disabled={selling} value={selling ? "all-rights-reserved" : license} onChange={(e) => setLicense(e.target.value)} className="w-full rounded-lg border border-red-900/50 bg-neutral-900 px-3 py-2 text-xs text-red-100">
                  <option value="CC-BY-4.0">CC BY 4.0</option>
                  <option value="CC-BY-SA-4.0">CC BY-SA 4.0</option>
                  <option value="CC-BY-NC-4.0">CC BY-NC 4.0</option>
                  <option value="public-domain">Public domain</option>
                  <option value="all-rights-reserved">All rights reserved</option>
                  <option value="consent-granted">Permission granted</option>
                </select>
              </div>

              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => { setShowUploadModal(false); setSelectedFile(null); setRights(false); }}
                  className="rounded-lg border border-red-900/60 px-4 py-2 text-xs text-red-400 hover:bg-neutral-900"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={uploading || !title.trim() || !author.trim() || !selectedFile}
                  className="rounded-lg bg-red-800 px-5 py-2 text-xs font-semibold uppercase tracking-wider text-red-100 shadow hover:bg-red-700 disabled:opacity-50"
                >
                  {uploading ? "Uploading…" : selling ? "Submit for sale" : "Submit free document"}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}
