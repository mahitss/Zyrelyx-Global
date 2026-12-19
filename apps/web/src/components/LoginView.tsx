"use client";

import { FormEvent, useState } from "react";

import { ApiError, login } from "@/src/lib/api";
import type { Actor } from "@/src/lib/types";

export function LoginView({ onSignedIn }: { onSignedIn: (actor: Actor) => void }) {
  const [username, setUsername] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [pending, setPending] = useState(false);

  async function onSubmit(event: FormEvent) {
    event.preventDefault();
    setPending(true);
    setError("");
    try {
      const actor = await login(username, password);
      onSignedIn({ sub: actor.sub, role: actor.role });
    } catch (cause) {
      if (cause instanceof ApiError && cause.status === 401) {
        setError("Username or password was rejected.");
      } else if (cause instanceof ApiError) {
        setError(cause.message);
      } else {
        setError("Gateway is unreachable.");
      }
    } finally {
      setPending(false);
    }
  }

  return (
    <main className="login-shell">
      <form className="login-card" onSubmit={onSubmit}>
        <p className="brand">SutureHook</p>
        <h1>Control console</h1>
        <p className="muted">Sign in with the control-plane operator account.</p>
        <label>
          Username
          <input
            name="username"
            autoComplete="username"
            value={username}
            onChange={(event) => setUsername(event.target.value)}
            required
          />
        </label>
        <label>
          Password
          <input
            name="password"
            type="password"
            autoComplete="current-password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
            required
          />
        </label>
        {error ? (
          <p className="form-error" role="alert">
            {error}
          </p>
        ) : null}
        <button type="submit" disabled={pending}>
          {pending ? "Signing in" : "Sign in"}
        </button>
      </form>
    </main>
  );
}
