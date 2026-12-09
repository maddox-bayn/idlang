import CorrectionMenu from "./CorrectionMenu";
import { useState, useRef } from "react";
import type { DirectMessage, User } from "../types";
import { messageAction, sendMessage } from "../api/socialClient";

interface Props {
  message: DirectMessage;
  userId: string;
  friends: User[];
  onUpdate: (m: DirectMessage) => void;
  onForward: (m: DirectMessage) => void;
}

export default function MessageActions({
  message,
  userId,
  friends,
  onUpdate,
  onForward,
}: Props) {
  const [open, setOpen] = useState(false);
  const [mode, setMode] = useState("");
  const [body, setBody] = useState(message.body);
  const [to, setTo] = useState("");
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [translationModel,setTranslationModel]=useState("");
  const [translation, setTranslation] = useState("");
  const [warning, setWarning] = useState("");
  const [notice, setNotice] = useState("");
  const attempt = useRef({ to: "", id: "" });
  const own = message.sender_id === userId;
  const recipients = friends.filter(
    (user) => user.id !== message.sender_id && user.id !== message.receiver_id,
  );
  async function run(action: string) {
    if (busy) return;
    setBusy(true);
    setError("");
    setNotice("");
    try {
      if (action === "forward") {
        if (attempt.current.to !== to)
          attempt.current = { to, id: crypto.randomUUID() };
        const sent = await sendMessage(
          userId,
          to,
          message.body,
          attempt.current.id,
        );
        onForward(sent);
        setNotice(
          "Forwarded to " + recipients.find((u) => u.id === to)?.display_name,
        );
        attempt.current = { to: "", id: "" };
      } else {
        const result = await messageAction(
          message.id,
          message.revision || 0,
          action,
          action === "edit" ? body : undefined,
        );
        if (action === "translate") {
          setTranslationModel(result.model || result.source || "");
          setTranslation(result.translation || "");
          setWarning(result.warning || "");
        } else {
          onUpdate({
            ...message,
            revision: result.revision,
            ...(action === "edit" ? { body: body.trim(), edited: true } : {}),
            ...(action === "delete"
              ? { body: "", deleted: true, pinned: false }
              : {}),
            ...(action === "pin" || action === "unpin"
              ? { pinned: action === "pin" }
              : {}),
          });
        }
      }
      setMode("");
      setOpen(false);
    } catch (err) {
      setError(
        err instanceof Error ? err.message : "Action failed. Please retry.",
      );
    } finally {
      setBusy(false);
    }
  }
  const button =
    "rounded px-2 py-1 text-left hover:bg-red-950 focus-visible:outline";
  return (
    <div className="mt-1 text-xs">
      <button
        type="button"
        aria-label="Message actions"
        aria-expanded={open}
        disabled={busy}
        className={button}
        onClick={() => {
          setOpen(!open);
          setMode("");
          setError("");
          setNotice("");
        }}
      >
        •••
      </button>
      {open && (
        <div className="space-y-2 rounded border border-red-900 bg-neutral-950 p-2 text-neutral-100">
          {!mode ? (
            <div className="flex flex-col">
              <button
                className={button}
                disabled={busy}
                onClick={() => void run("translate")}
              >
                Translate to Idoma
              </button>
              {own && (
                <button
                  className={button}
                  onClick={() => {
                    setBody(message.body);
                    setMode("edit");
                  }}
                  disabled={busy}
                >
                  Edit
                </button>
              )}
              <button
                className={button}
                onClick={() => setMode("forward")}
                disabled={busy}
              >
                Forward
              </button>
              <button
                className={button}
                onClick={() => void run(message.pinned ? "unpin" : "pin")}
                disabled={busy}
              >
                {message.pinned ? "Unpin" : "Pin"}
              </button>
              {own && (
                <button
                  className={button}
                  onClick={() => setMode("delete")}
                  disabled={busy}
                >
                  Delete
                </button>
              )}
            </div>
          ) : (
            <>
              {mode === "edit" && (
                <textarea
                  aria-label="Edit message"
                  className="w-full bg-neutral-900 p-2"
                  value={body}
                  onChange={(e) => setBody(e.target.value)}
                />
              )}
              {mode === "forward" && (
                <select
                  aria-label="Forward to"
                  className="w-full bg-neutral-900"
                  value={to}
                  onChange={(e) => setTo(e.target.value)}
                >
                  <option value="">
                    {recipients.length
                      ? "Choose a friend"
                      : "No other connected friends"}
                  </option>
                  {recipients.map((user) => (
                    <option key={user.id} value={user.id}>
                      {user.display_name}
                    </option>
                  ))}
                </select>
              )}
              {mode === "delete" && <p>Delete this message for both people?</p>}
              <button
                className={button}
                disabled={
                  busy ||
                  (mode === "edit" && !body.trim()) ||
                  (mode === "forward" && !to)
                }
                onClick={() => void run(mode)}
              >
                {mode === "edit"
                  ? "Save edit"
                  : mode === "forward"
                    ? "Send copy"
                    : "Delete for both"}
              </button>
              <button
                className={button}
                disabled={busy}
                onClick={() => setMode("")}
              >
                Cancel
              </button>
            </>
          )}
          {busy && <p role="status">Working…</p>}
          {error && <p role="alert">{error}</p>}
        </div>
      )}
      {notice && <p role="status">{notice}</p>}
      {translation && (
        <div className="mt-2 border-t border-white/25 pt-2">
          <strong>Idoma translation</strong><CorrectionMenu language="English" model={translationModel} input={message.body} original={translation} />
          <p className="whitespace-pre-wrap">{translation}</p>
          {warning && <p>{warning}</p>}
          <button className={button} onClick={() => setTranslation("")}>
            Hide translation
          </button>
        </div>
      )}
    </div>
  );
}
