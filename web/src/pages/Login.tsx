import { useState, type FormEvent, type ReactNode } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useSearchParams } from "react-router";
import { api, ApiError, oauthURL, type OAuthStart, type SecondFactor, type SignInProvider, type SignInResponse } from "../api";
import { keys, useAuthOptions } from "../queries";
import { Button, ErrorNote, Field, Icon, inputClass, LoadBoundary, Logo, Observatory, Pending } from "../ui";
import { assertPasskey } from "../webauthn";

export function AuthShell({ title, subtitle, children }: { title: string; subtitle?: ReactNode; children: ReactNode }) {
  return (
    <main className="flex min-h-full flex-col bg-surface md:grid md:grid-cols-[1.1fr_1fr] md:grid-rows-1 md:p-4">
      <div aria-hidden="true" className="auth-art relative m-3 mb-0 max-h-[min(42svh,23rem)] flex-[4_0_6.5rem] overflow-hidden rounded-surface bg-accent-soft sm:basis-36 md:order-last md:m-0 md:max-h-none md:rounded-[1.5rem]">
        <Observatory sizes="(min-width: 48rem) 48vw, 100vw" className="object-[center_58%]" />
      </div>
      <div className="flex flex-[1_0_auto] flex-col justify-center px-6 py-8 md:px-10 md:py-12">
        <div className="mx-auto w-full max-w-[23rem]">
          <div className="mb-8 md:mb-12"><Logo className="text-[2rem]" /></div>
          <LoadBoundary>
            <h1 className="font-display text-[2.5rem] leading-[1.05] font-medium tracking-tight text-balance md:text-[2.875rem]">{title}</h1>
            {subtitle && <p className="mt-2 text-base leading-snug text-pretty text-muted">{subtitle}</p>}
            <div className="mt-7 [&_button.w-full]:min-h-11 [&_input.w-full]:h-11">{children}</div>
          </LoadBoundary>
        </div>
      </div>
    </main>
  );
}

/** Only same-origin paths, so ?next= cannot bounce a fresh session elsewhere. */
export function safeNext(next: string | null): string {
  return next && next.startsWith("/") && !next.startsWith("//") ? next : "/";
}

export function useSignIn() {
  const navigate = useNavigate();
  const queryClient = useQueryClient();
  const [params] = useSearchParams();
  const next = safeNext(params.get("next"));
  return (r: SignInResponse) => {
    if (r.status === "signed_in") {
      // clear, not invalidate: a refetch of the pending login would fail now that it is used up.
      queryClient.clear();
      void navigate(next, { replace: true });
      return;
    }
    queryClient.setQueryData(keys.secondFactor, r);
    void navigate(`/login?second_factor=1&next=${encodeURIComponent(next)}`);
  };
}

export function ProviderButtons({ providers, start }: { providers: SignInProvider[]; start: OAuthStart }) {
  if (providers.length === 0) return null;
  return (
    <div className="space-y-2">
      {providers.map((p) => (
        <Button key={p.id} className="w-full" onClick={() => location.assign(oauthURL(p.id, start))}>
          Continue with {p.name}
        </Button>
      ))}
    </div>
  );
}

export function OrDivider() {
  return (
    <div className="my-5 flex items-center gap-4 text-xs text-faint" aria-hidden="true">
      <span className="h-px flex-1 bg-line" />
      or
      <span className="h-px flex-1 bg-line" />
    </div>
  );
}

const urlError = (params: URLSearchParams) => {
  const e = params.get("error");
  return e ? new Error(e) : null;
};

export function Login() {
  const [params, setParams] = useSearchParams();
  const queryClient = useQueryClient();
  const awaitingFactor = params.has("second_factor");
  const pending = useQuery({ queryKey: keys.secondFactor, queryFn: api.auth.secondFactor, enabled: awaitingFactor, staleTime: Infinity });

  const restart = () => {
    queryClient.removeQueries({ queryKey: keys.secondFactor });
    const next = params.get("next");
    setParams(next ? { next } : {}, { replace: true });
  };

  if (awaitingFactor && pending.isPending) {
    return (
      <AuthShell title="Sign in">
        <Pending />
      </AuthShell>
    );
  }
  if (awaitingFactor && pending.data?.status === "second_factor") {
    return <SecondFactorStep factors={pending.data.second_factors} onRestart={restart} />;
  }
  return <FirstFactorStep expired={awaitingFactor && pending.isError} />;
}

function FirstFactorStep({ expired }: { expired: boolean }) {
  const [params] = useSearchParams();
  const options = useAuthOptions();
  const signIn = useSignIn();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const passkey = useMutation({
    mutationFn: async () => api.auth.passkeyFinish(await assertPasskey(await api.auth.passkeyBegin())),
    onSuccess: signIn,
  });
  const withPassword = useMutation({
    mutationFn: () => api.auth.password(email, password),
    onSuccess: signIn,
    onError: () => setPassword(""),
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    withPassword.mutate();
  };
  const passwordError =
    withPassword.error instanceof ApiError && withPassword.error.status === 401 ? new Error("That email and password don't match.") : withPassword.error;
  const error = passkey.error ?? passwordError ?? (expired ? new Error("That sign-in expired. Start again.") : urlError(params));

  if (options.isPending) {
    return (
      <AuthShell title="Sign in">
        <Pending />
      </AuthShell>
    );
  }
  if (options.data?.setup_required) {
    return (
      <AuthShell title="Set up Byname" subtitle="Nobody can sign in yet.">
        <div className="space-y-3">
          <ErrorNote error={error} />
          <p className="rounded-control border border-line bg-subtle p-3 text-xs leading-relaxed text-muted">
            When Byname starts, the server log prints a one-time setup link. Open it to create the first account with a passkey or a configured sign-in
            provider. Restart Byname to print a fresh link.
          </p>
        </div>
      </AuthShell>
    );
  }

  const providers = options.data?.providers ?? [];
  return (
    <AuthShell title="Sign in" subtitle="See how your brand shows up in AI answers, search, and social.">
      <div className="space-y-3">
        <ErrorNote error={error ?? options.error} />
        <Button variant="primary" className="w-full" onClick={() => passkey.mutate()} disabled={passkey.isPending}>
          <Icon name="key" className="size-3.5" />
          {passkey.isPending ? "Waiting for your passkey…" : "Sign in with passkey"}
        </Button>
        <ProviderButtons providers={providers} start={{ intent: "login", next: safeNext(params.get("next")) }} />
      </div>
      {options.data?.password_login && (
        <>
          <OrDivider />
          <form onSubmit={submit} className="space-y-3">
            <Field label="Email">
              <input className={inputClass} type="email" autoComplete="username" required value={email} onChange={(e) => setEmail(e.target.value)} />
            </Field>
            <Field label="Password">
              <input className={inputClass} type="password" autoComplete="current-password" required value={password} onChange={(e) => setPassword(e.target.value)} />
            </Field>
            <Button type="submit" className="w-full" disabled={withPassword.isPending}>
              {withPassword.isPending ? "Checking…" : "Sign in with password"}
            </Button>
            <p className="text-xs text-muted">You’ll also need a code from your authenticator app or a passkey.</p>
          </form>
        </>
      )}
      <p className="mt-6 border-t border-line pt-5 text-xs leading-relaxed text-muted">
        <span className="font-medium text-fg">New here?</span> Ask a teammate for an invite from Settings → Team.
      </p>
    </AuthShell>
  );
}

function SecondFactorStep({ factors, onRestart }: { factors: SecondFactor[]; onRestart: () => void }) {
  const signIn = useSignIn();
  const [code, setCode] = useState("");
  const takesCode = factors.includes("totp") || factors.includes("recovery_code");
  const takesPasskey = factors.includes("passkey");
  const withCode = useMutation({
    mutationFn: () => api.auth.secondFactorCode(code.replace(/\s/g, "")),
    onSuccess: signIn,
  });
  const passkey = useMutation({
    mutationFn: async () => api.auth.secondFactorPasskeyFinish(await assertPasskey(await api.auth.secondFactorPasskeyBegin())),
    onSuccess: signIn,
  });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (code.trim()) withCode.mutate();
  };

  return (
    <AuthShell
      title="Confirm it's you"
      subtitle={
        takesCode
          ? "Enter the 6-digit code from your authenticator app, or one of your recovery codes."
          : "Use one of your passkeys to finish signing in."
      }
    >
      <div className="space-y-3">
        {takesCode && (
          <form onSubmit={submit} className="space-y-3">
            <Field label="Code">
              <input
                className={inputClass}
                autoComplete="one-time-code"
                autoCapitalize="none"
                spellCheck={false}
                required
                autoFocus
                placeholder="123456 or abcd-efgh-ijkl-mnop"
                value={code}
                onChange={(e) => setCode(e.target.value)}
              />
            </Field>
            <Button type="submit" variant="primary" className="w-full" disabled={withCode.isPending}>
              {withCode.isPending ? "Checking…" : "Verify"}
            </Button>
            <ErrorNote error={withCode.error} />
          </form>
        )}
        {takesCode && takesPasskey && <OrDivider />}
        {takesPasskey && (
          <Button variant={takesCode ? "secondary" : "primary"} className="w-full" onClick={() => passkey.mutate()} disabled={passkey.isPending}>
            <Icon name="key" className="size-3.5" />
            {passkey.isPending ? "Waiting for your passkey…" : "Use a passkey"}
          </Button>
        )}
        <ErrorNote error={passkey.error} />
      </div>
      <p className="mt-5 text-xs text-muted">
        Wrong account?{" "}
        <button type="button" onClick={onRestart} className="text-fg underline underline-offset-2 hover:opacity-70">
          Start over
        </button>
      </p>
    </AuthShell>
  );
}
