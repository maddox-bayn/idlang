import { useRef, useState } from "react";

export default function ProfileInvite({ userId }: { userId: string }) {
  const field = useRef<HTMLInputElement>(null);
  const [notice, setNotice] = useState("");
  const url = new URL("https://www.idlang.com.ng/");
  url.searchParams.set("invite", userId);
  const text = "Connect with me on Idlang and explore the Idoma language and culture.";
  const message = encodeURIComponent(text + " " + url.href);
  const action = "rounded-lg border border-red-900 px-3 py-2 text-center text-sm hover:bg-red-950";

  async function copy() {
    try {
      await navigator.clipboard.writeText(url.href);
      setNotice("Invitation link copied.");
    } catch {
      field.current?.focus();
      field.current?.select();
      setNotice("Select Copy on your device to copy the highlighted link.");
    }
  }

  async function share() {
    setNotice("");
    try {
      await navigator.share({ title: "Connect on Idlang", text, url: url.href });
    } catch (error) {
      if (error instanceof Error && error.name === "AbortError") return;
      setNotice("Sharing is unavailable. Copy your link to send it in another app.");
    }
  }

  return (
    <details className="rounded-xl border border-red-900/50 bg-neutral-900/50">
      <summary className="cursor-pointer p-4 text-sm font-semibold text-red-200">Invite friends to connect</summary>
      <div className="space-y-3 px-4 pb-4">
        <p className="text-sm text-neutral-300">Friends can sign in or join Idlang, then send you a connection request.</p>
        <div className="flex gap-2">
          <input ref={field} aria-label="Your invitation link" readOnly value={url.href}
            onFocus={event => event.currentTarget.select()}
            className="min-w-0 flex-1 rounded-lg border border-neutral-700 bg-black px-3 text-sm" />
          <button type="button" className="rounded-lg bg-red-800 px-3 py-2 text-sm font-semibold text-white hover:bg-red-700" onClick={copy}>Copy link</button>
        </div>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
          <a className={action} href={`https://wa.me/?text=${message}`} target="_blank" rel="noreferrer">WhatsApp</a>
          <a className={action} href={`sms:?body=${message}`}>Text message</a>
          <a className={action} href={`https://t.me/share/url?url=${encodeURIComponent(url.href)}&text=${encodeURIComponent(text)}`} target="_blank" rel="noreferrer">Telegram</a>
          <a className={action} href={`mailto:?subject=Connect%20on%20Idlang&body=${message}`}>Email</a>
          {typeof navigator.share === "function" && <button className={action} type="button" onClick={share}>More apps</button>}
        </div>
        {notice && <p className="text-sm text-red-200" role="status">{notice}</p>}
      </div>
    </details>
  );
}
