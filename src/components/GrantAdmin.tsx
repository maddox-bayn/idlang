import { useState, type FormEvent } from "react";
import { grantAdminAccess, type AdminAccount } from "../api/socialClient";

export default function GrantAdmin({ account, onGranted }: { account: AdminAccount; onGranted: () => void }) {
  const [confirming, setConfirming] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function confirm(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (busy) return;
    const form = event.currentTarget;
    const password = String(new FormData(form).get("password") || "");
    form.reset();
    setBusy(true);
    setError("");
    try {
      await grantAdminAccess(account.id, password);
      onGranted();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Could not grant admin access.");
    } finally {
      setBusy(false);
    }
  }
  if (!confirming) return <button className="underline" onClick={() => setConfirming(true)}>Make admin</button>;
  return <form onSubmit={confirm} className="space-y-2">
    <p>Grant administrator access to <strong>@{account.username}</strong>?</p>
    <label className="block">Your current administrator password
      <input className="block w-full rounded bg-neutral-900 p-2" autoFocus required type="password" name="password" autoComplete="current-password" />
    </label>
    {error && <p role="alert">{error}</p>}
    <button className="rounded bg-red-800 px-3 py-1" disabled={busy}>Confirm promotion</button>
    <button className="ml-3" type="button" disabled={busy} onClick={() => {setConfirming(false); setError("");}}>Cancel</button>
  </form>;
}
