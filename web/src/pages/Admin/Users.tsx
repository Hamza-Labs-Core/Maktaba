// Admin user management (Story 10.1 AC-3 surface).
//
// Real contracts — the server exposes only MUTATION routes; there is no
// `GET /api/users` list or `GET /api/users/{id}`:
//   POST   /api/users                                  { username, password, is_admin }
//   PATCH  /api/users/{id}                             { username?, password?, is_admin? }
//   DELETE /api/users/{id}
//   POST   /api/users/{id}/unlock
//   DELETE /api/users/{id}/sessions/{session_id}
//   DELETE /api/users/{id}/refresh-tokens/{family_id}
//   POST   /api/users/{id}/reset-password  { mode: "temporary" }
//          | { mode: "set", password, must_change? }
//          -> { temporary_password?, must_change_password, sessions_revoked }
//   GET    /api/users/{id}/rights          -> { rights: ["review"] }
//   PUT    /api/users/{id}/rights/review   (DELETE takes it back) -> { rights }
//
// Epic 62 story 62.03: a "Can review and correct transcripts" switch per user, shown while a
// plugin with a reviewer screen is installed (GET /api/plugin-screens lists, for an admin,
// every installed screen with its role).
//
// There is no mailer, so a forgotten password is reset here by an admin:
// either a temporary password the user must change at the next sign-in
// (shown once, to hand over) or a password the admin types. Either way
// the user's sessions are signed out.
//
// Because no listing endpoint exists, rendering a "full roster" table
// would be a false green (see Settings.tsx for this project's deferral
// convention). Instead the table tracks users created/added in this
// browser (persisted to localStorage) and the management actions work
// against any user by ID. The user shape is {id, username, is_admin} —
// no email/role-string/created-date/lock-status is returned by the API.
import { useEffect, useId, useState } from "react";
import { Button } from "@ds/components/Button/Button";
import { Badge } from "@ds/components/Badge/Badge";
import { Modal } from "@ds/components/Modal/Modal";
import { Input } from "@ds/components/Input/Input";
import { Checkbox } from "@ds/components/Choice/Checkbox";
import { Toggle } from "@ds/components/Choice/Toggle";
import { Radio, RadioGroup } from "@ds/components/Choice/Radio";
import { EmptyState } from "@ds/components/EmptyState/EmptyState";
import { useToast } from "@ds/components/Toast/Toast";
import { api, ApiError } from "../../lib/api";
import { bidiIsolate, useI18n } from "../../lib/i18n";
import { AdminGate } from "../../components/AdminGate";
import { RegistrationToggle } from "./RegistrationToggle";
import { TitleRow } from "../../help/HelpLink";
import { useMyParental } from "../../lib/parental";
import { ChildrenTime } from "../Parental/FamilyTime";
import type { CloudLinkInfo } from "../Profile/CloudLink";

interface AdminUser {
  id: string;
  username: string;
  is_admin: boolean;
}

const ROSTER_KEY = "mkt:admin:knownUsers";

// The roster is browser storage anyone (or an old build) may have written,
// so keep only entries that look like users: a corrupt value ("null", {},
// [null], ...) must not crash the page.
function readRoster(): AdminUser[] {
  try {
    const raw = localStorage.getItem(ROSTER_KEY);
    if (!raw) return [];
    const parsed: unknown = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    return parsed.flatMap((u: unknown) => {
      if (!u || typeof u !== "object") return [];
      const { id, username, is_admin } = u as Partial<Record<keyof AdminUser, unknown>>;
      if (typeof id !== "string" || id === "") return [];
      return [
        { id, username: typeof username === "string" ? username : "", is_admin: is_admin === true },
      ];
    });
  } catch {
    /* ignored — locked-down or corrupt storage */
  }
  return [];
}

/**
 * Whether an installed plugin has a screen for reviewers (Epic 62): only then does the review
 * right open anything. False until the home answers, and on any failure.
 */
export function useReviewerScreens(enabled = true): boolean {
  const [has, setHas] = useState(false);
  useEffect(() => {
    if (!enabled) return;
    let live = true;
    api
      .get<{ screens?: { role?: string }[] }>("/api/plugin-screens")
      .then((r) => live && setHas((r?.screens ?? []).some((s) => s.role === "reviewer")))
      .catch(() => live && setHas(false));
    return () => {
      live = false;
    };
  }, [enabled]);
  return has;
}

function writeRoster(users: AdminUser[]) {
  try {
    localStorage.setItem(ROSTER_KEY, JSON.stringify(users));
  } catch {
    /* ignored */
  }
}

export function AdminUsers() {
  return (
    <AdminGate>
      <UsersInner />
    </AdminGate>
  );
}

function UsersInner() {
  const { t } = useI18n();
  const toast = useToast();
  const [users, setUsers] = useState<AdminUser[]>(readRoster);
  const [createOpen, setCreateOpen] = useState(false);
  const [editing, setEditing] = useState<AdminUser | null>(null);
  const [deleting, setDeleting] = useState<AdminUser | null>(null);
  const [revoking, setRevoking] = useState<AdminUser | null>(null);
  const [resetting, setResetting] = useState<AdminUser | null>(null);

  // the restricted accounts, from the home (GET /api/parental/children)
  const restrictedAccounts = useMyParental().children;
  // Epic 62 story 62.03: the review right, while a plugin has a reviewer screen
  // (asked once the roster has someone to show it for)
  const reviewers = useReviewerScreens(users.length > 0);
  const reviewNote = useId();

  function persist(next: AdminUser[]) {
    setUsers(next);
    writeRoster(next);
  }

  function upsert(u: AdminUser) {
    const idx = users.findIndex((x) => x.id === u.id);
    persist(idx >= 0 ? users.map((x) => (x.id === u.id ? u : x)) : [...users, u]);
  }

  async function unlock(u: AdminUser) {
    try {
      await api.post(`/api/users/${encodeURIComponent(u.id)}/unlock`);
      toast.show({ tone: "success", message: t("admin.users.unlocked") });
    } catch (e) {
      toast.show({ tone: "error", message: errMessage(e, t) });
    }
  }

  return (
    <section className="mkt-page mkt-admin">
      <header className="mkt-page__header">
        <TitleRow>
          <h1>{t("admin.users.title")}</h1>
        </TitleRow>
        <Button onClick={() => setCreateOpen(true)}>{t("admin.users.add")}</Button>
      </header>

      <p className="mkt-muted mkt-admin__note">{t("admin.users.note")}</p>

      <RegistrationToggle />

      {users.length === 0 ? (
        <EmptyState
          title={t("admin.users.empty.title")}
          description={t("admin.users.empty.desc")}
        />
      ) : (
        <table className="mkt-table" aria-label={t("admin.users.title")}>
          <thead>
            <tr>
              <th>{t("admin.users.col.username")}</th>
              <th>{t("admin.users.col.role")}</th>
              <th>{t("admin.users.col.id")}</th>
              {reviewers && <th>{t("admin.users.col.review")}</th>}
              <th>{t("common.actions")}</th>
            </tr>
          </thead>
          <tbody>
            {users.map((u) => (
              <tr key={u.id}>
                <td>{u.username}</td>
                <td>
                  <Badge tone={u.is_admin ? "accent" : "neutral"}>
                    {u.is_admin ? t("admin.users.role.admin") : t("admin.users.role.user")}
                  </Badge>
                </td>
                <td>
                  <span className="mkt-mono mkt-truncate">{u.id}</span>
                </td>
                {reviewers && (
                  <td>
                    <ReviewRightSwitch user={u} describedBy={reviewNote} />
                  </td>
                )}
                <td className="mkt-row-actions">
                  <Button size="sm" variant="ghost" onClick={() => setEditing(u)}>
                    {t("common.edit")}
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => unlock(u)}>
                    {t("admin.users.unlock")}
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => setResetting(u)}>
                    {t("admin.users.resetPassword")}
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => setRevoking(u)}>
                    {t("admin.users.sessions")}
                  </Button>
                  <Button size="sm" variant="ghost" onClick={() => setDeleting(u)}>
                    {t("common.delete")}
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      )}
      {reviewers && users.length > 0 && (
        <p id={reviewNote} className="mkt-muted">
          {t("admin.users.review.note")}
        </p>
      )}

      {/* Epic 57 story 57.15: Users > the user > Time, for each restricted account */}
      <section className="mkt-admin__time" aria-labelledby="mkt-admin-time-title">
        <h2 id="mkt-admin-time-title">{t("parental.family.title")}</h2>
        <p className="mkt-muted">{t("parental.family.intro")}</p>
        {restrictedAccounts.length > 0 ? (
          <ChildrenTime accounts={restrictedAccounts} />
        ) : (
          <p className="mkt-muted">{t("family.users.none")}</p>
        )}
      </section>

      {createOpen && (
        <UserFormModal
          mode="create"
          onClose={() => setCreateOpen(false)}
          onSaved={(u) => {
            upsert(u);
            setCreateOpen(false);
          }}
        />
      )}
      {editing && (
        <UserFormModal
          mode="edit"
          user={editing}
          onClose={() => setEditing(null)}
          onSaved={(u) => {
            upsert(u);
            setEditing(null);
          }}
        />
      )}
      {deleting && (
        <DeleteModal
          user={deleting}
          onClose={() => setDeleting(null)}
          onDeleted={(id) => {
            persist(users.filter((x) => x.id !== id));
            setDeleting(null);
          }}
        />
      )}
      {revoking && <RevokeModal user={revoking} onClose={() => setRevoking(null)} />}
      {resetting && <ResetPasswordModal user={resetting} onClose={() => setResetting(null)} />}
    </section>
  );
}

// ReviewRightSwitch is one user's review right (Epic 62 story 62.03): they may then correct
// transcripts in the libraries where their library role is write or admin. An admin holds it
// always (the switch is on and fixed). Nothing is shown until the home answers.
export function ReviewRightSwitch({
  user,
  describedBy,
}: {
  user: AdminUser;
  describedBy?: string;
}) {
  const { t } = useI18n();
  const toast = useToast();
  const [on, setOn] = useState<boolean | undefined>(user.is_admin ? true : undefined);
  const [busy, setBusy] = useState(false);
  const path = `/api/users/${encodeURIComponent(user.id)}/rights`;

  useEffect(() => {
    if (user.is_admin) return;
    let live = true;
    api
      .get<{ rights?: string[] }>(path)
      .then((r) => live && setOn((r?.rights ?? []).includes("review")))
      .catch(() => live && setOn(undefined));
    return () => {
      live = false;
    };
  }, [path, user.is_admin]);

  if (on === undefined) return null;
  const name = bidiIsolate(user.username || user.id);
  return (
    <Toggle
      label={t("admin.users.review.label")}
      aria-describedby={describedBy}
      title={user.is_admin ? t("admin.users.review.admin") : undefined}
      checked={on}
      disabled={user.is_admin || busy}
      aria-busy={busy || undefined}
      onChange={async (e) => {
        const want = e.target.checked;
        setBusy(true);
        try {
          const r = want
            ? await api.put<{ rights?: string[] }>(`${path}/review`, {})
            : await api.delete<{ rights?: string[] }>(`${path}/review`);
          setOn(r?.rights ? r.rights.includes("review") : want);
          toast.show({
            tone: "success",
            message: t(want ? "admin.users.review.granted" : "admin.users.review.revoked", {
              name,
            }),
          });
        } catch (err) {
          toast.show({ tone: "error", message: errMessage(err, t) });
        } finally {
          setBusy(false);
        }
      }}
    />
  );
}

function errMessage(e: unknown, t: (k: string) => string): string {
  if (e instanceof ApiError) return e.problem.detail || e.problem.title;
  return t("common.error");
}

function UserFormModal({
  mode,
  user,
  onClose,
  onSaved,
}: {
  mode: "create" | "edit";
  user?: AdminUser;
  onClose: () => void;
  onSaved: (u: AdminUser) => void;
}) {
  const { t } = useI18n();
  const toast = useToast();
  const [username, setUsername] = useState(user?.username ?? "");
  const [password, setPassword] = useState("");
  const [isAdmin, setIsAdmin] = useState(user?.is_admin ?? false);
  const [busy, setBusy] = useState(false);

  async function submit() {
    setBusy(true);
    try {
      if (mode === "create") {
        const created = await api.post<AdminUser | undefined>("/api/users", {
          username,
          password,
          is_admin: isAdmin,
        });
        // A response without a user can't be added to the roster.
        if (!created || typeof created !== "object" || !created.id) throw new Error("no user");
        toast.show({ tone: "success", message: t("admin.users.created") });
        onSaved(created);
      } else if (user) {
        const body: Record<string, unknown> = {};
        if (username !== user.username) body.username = username;
        if (password) body.password = password;
        if (isAdmin !== user.is_admin) body.is_admin = isAdmin;
        const updated = await api.patch<AdminUser>(
          `/api/users/${encodeURIComponent(user.id)}`,
          body
        );
        toast.show({ tone: "success", message: t("admin.users.updated") });
        onSaved(updated);
      }
    } catch (e) {
      toast.show({ tone: "error", message: errMessage(e, t) });
    } finally {
      setBusy(false);
    }
  }

  const passwordRequired = mode === "create";
  // In edit mode Save needs at least one change (no empty PATCH).
  const changed =
    mode === "create" ||
    (!!user && (username !== user.username || password !== "" || isAdmin !== user.is_admin));
  const valid = username.trim() !== "" && (!passwordRequired || password !== "") && changed;

  return (
    <Modal
      open
      onClose={onClose}
      title={mode === "create" ? t("admin.users.create.title") : t("admin.users.edit.title")}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button onClick={submit} loading={busy} disabled={!valid}>
            {t("common.save")}
          </Button>
        </>
      }
    >
      <form
        className="mkt-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (valid) void submit();
        }}
      >
        <Input
          label={t("admin.users.field.username")}
          value={username}
          onChange={(e) => setUsername(e.target.value)}
          autoComplete="off"
          required
        />
        <Input
          type="password"
          label={
            passwordRequired ? t("admin.users.field.password") : t("admin.users.field.newPassword")
          }
          description={passwordRequired ? undefined : t("common.optional")}
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          autoComplete="new-password"
          required={passwordRequired}
        />
        <Checkbox
          label={t("admin.users.field.admin")}
          checked={isAdmin}
          onChange={(e) => setIsAdmin(e.target.checked)}
        />
        {/* Lets Enter in a field submit (the visible Save sits in the footer). */}
        <button type="submit" hidden tabIndex={-1} />
      </form>
    </Modal>
  );
}

function DeleteModal({
  user,
  onClose,
  onDeleted,
}: {
  user: AdminUser;
  onClose: () => void;
  onDeleted: (id: string) => void;
}) {
  const { t } = useI18n();
  const toast = useToast();
  const [busy, setBusy] = useState(false);

  async function confirm() {
    setBusy(true);
    try {
      await api.delete(`/api/users/${encodeURIComponent(user.id)}`);
      toast.show({ tone: "success", message: t("admin.users.deleted") });
      onDeleted(user.id);
    } catch (e) {
      toast.show({ tone: "error", message: errMessage(e, t) });
      setBusy(false);
    }
  }

  return (
    <Modal
      open
      onClose={onClose}
      dismissable={false}
      title={t("admin.users.delete.title")}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button variant="destructive" onClick={confirm} loading={busy}>
            {t("common.delete")}
          </Button>
        </>
      }
    >
      <p>{t("admin.users.delete.confirm", { name: user.username })}</p>
    </Modal>
  );
}

function RevokeModal({ user, onClose }: { user: AdminUser; onClose: () => void }) {
  const { t } = useI18n();
  const toast = useToast();
  const [sessionId, setSessionId] = useState("");
  const [familyId, setFamilyId] = useState("");
  const [busy, setBusy] = useState(false);

  async function revoke(path: string, ok: boolean) {
    if (!ok) return;
    setBusy(true);
    try {
      await api.delete(path);
      toast.show({ tone: "success", message: t("admin.users.sessions.revoked") });
    } catch (e) {
      toast.show({ tone: "error", message: errMessage(e, t) });
    } finally {
      setBusy(false);
    }
  }

  const uid = encodeURIComponent(user.id);

  return (
    <Modal open onClose={onClose} title={t("admin.users.sessions.title")}>
      <p className="mkt-muted">{t("admin.users.sessions.desc")}</p>
      <div className="mkt-form">
        <Input
          label={t("admin.users.sessions.sessionId")}
          value={sessionId}
          onChange={(e) => setSessionId(e.target.value)}
        />
        <Button
          variant="destructive"
          size="sm"
          loading={busy}
          disabled={!sessionId.trim()}
          onClick={() =>
            revoke(
              `/api/users/${uid}/sessions/${encodeURIComponent(sessionId)}`,
              !!sessionId.trim()
            )
          }
        >
          {t("admin.users.sessions.revokeSession")}
        </Button>
        <hr />
        <Input
          label={t("admin.users.sessions.familyId")}
          value={familyId}
          onChange={(e) => setFamilyId(e.target.value)}
        />
        <Button
          variant="destructive"
          size="sm"
          loading={busy}
          disabled={!familyId.trim()}
          onClick={() =>
            revoke(
              `/api/users/${uid}/refresh-tokens/${encodeURIComponent(familyId)}`,
              !!familyId.trim()
            )
          }
        >
          {t("admin.users.sessions.revokeFamily")}
        </Button>
      </div>
      <UserCloudLink user={user} />
    </Modal>
  );
}

// UserCloudLink is the user's Maktaba Cloud link (Epic 42.7: GET / DELETE
// /api/users/{id}/cloud-link, admins only on the server): who it is linked to and its
// scope, and Unlink, which ends that user's sign-ins through the cloud at once. Not shown
// on a home without linked accounts.
function UserCloudLink({ user }: { user: AdminUser }) {
  const { t } = useI18n();
  const toast = useToast();
  const [link, setLink] = useState<CloudLinkInfo | null | undefined>(undefined);
  const [busy, setBusy] = useState(false);
  const path = `/api/users/${encodeURIComponent(user.id)}/cloud-link`;

  useEffect(() => {
    let live = true;
    api
      .get<{ link: CloudLinkInfo | null }>(path)
      .then((r) => live && setLink(r?.link ?? null))
      .catch(() => live && setLink(undefined));
    return () => {
      live = false;
    };
  }, [path]);

  if (link === undefined) return null;
  return (
    <section className="mkt-admin-cloud-link" aria-labelledby="mkt-admin-cloud-link-title">
      <hr />
      <h3 id="mkt-admin-cloud-link-title">{t("cloudLink.title")}</h3>
      {link === null ? (
        <p className="mkt-muted">{t("admin.users.cloud.none")}</p>
      ) : (
        <>
          <p>
            {t("cloudLink.linkedTo")} <bdi>{link.cloud_label || link.cloud_user_id}</bdi>{" "}
            <Badge tone={link.scope === "manage" ? "warn" : "neutral"}>
              {t(`cloudLink.scope.${link.scope}`)}
            </Badge>
          </p>
          <Button
            variant="destructive"
            size="sm"
            loading={busy}
            onClick={async () => {
              setBusy(true);
              try {
                await api.delete(path);
                setLink(null);
                toast.show({ tone: "success", message: t("cloudLink.unlinked") });
              } catch (e) {
                toast.show({ tone: "error", message: errMessage(e, t) });
              } finally {
                setBusy(false);
              }
            }}
          >
            {t("cloudLink.unlink")}
          </Button>
        </>
      )}
    </section>
  );
}

interface ResetResult {
  temporary_password?: string;
  must_change_password: boolean;
  sessions_revoked: number;
}

// ResetPasswordModal is the admin's answer to a forgotten password (no
// mailer): a temporary password shown once, which the user must change
// at the next sign-in, or a password the admin types.
function ResetPasswordModal({ user, onClose }: { user: AdminUser; onClose: () => void }) {
  const { t } = useI18n();
  const toast = useToast();
  const [mode, setMode] = useState<"temporary" | "set">("temporary");
  const [password, setPassword] = useState("");
  const [mustChange, setMustChange] = useState(false);
  const [busy, setBusy] = useState(false);
  const [temporary, setTemporary] = useState<string | null>(null);
  const [copied, setCopied] = useState(false);

  const valid = mode === "temporary" || password.length >= 8;

  async function submit() {
    if (!valid) return;
    setBusy(true);
    try {
      const body =
        mode === "temporary"
          ? { mode }
          : { mode, password, ...(mustChange ? { must_change: true } : {}) };
      const res = await api.post<ResetResult>(
        `/api/users/${encodeURIComponent(user.id)}/reset-password`,
        body
      );
      toast.show({
        tone: "success",
        message: t("admin.users.reset.done", { count: res.sessions_revoked }),
      });
      if (res.temporary_password) {
        setTemporary(res.temporary_password);
        setPassword("");
        setBusy(false);
      } else {
        onClose();
      }
    } catch (e) {
      toast.show({ tone: "error", message: errMessage(e, t) });
      setBusy(false);
    }
  }

  async function copy() {
    if (!temporary) return;
    try {
      await navigator.clipboard.writeText(temporary);
      setCopied(true);
    } catch {
      toast.show({ tone: "error", message: t("admin.users.reset.copyFailed") });
    }
  }

  if (temporary) {
    return (
      <Modal
        open
        onClose={onClose}
        dismissable={false}
        title={t("admin.users.reset.title", { name: user.username })}
        footer={<Button onClick={onClose}>{t("admin.users.reset.close")}</Button>}
      >
        <p>{t("admin.users.reset.tempIntro", { name: user.username })}</p>
        <div className="mkt-form">
          <Input
            label={t("admin.users.reset.tempLabel")}
            value={temporary}
            readOnly
            className="mkt-mono"
            onFocus={(e) => e.currentTarget.select()}
          />
          <Button size="sm" variant="secondary" onClick={copy}>
            {copied ? t("admin.users.reset.copied") : t("admin.users.reset.copy")}
          </Button>
        </div>
        <p className="mkt-muted">{t("admin.users.reset.tempOnce")}</p>
      </Modal>
    );
  }

  return (
    <Modal
      open
      onClose={onClose}
      title={t("admin.users.reset.title", { name: user.username })}
      footer={
        <>
          <Button variant="ghost" onClick={onClose}>
            {t("common.cancel")}
          </Button>
          <Button variant="destructive" onClick={submit} loading={busy} disabled={!valid}>
            {t("admin.users.reset.submit")}
          </Button>
        </>
      }
    >
      <form
        className="mkt-form"
        onSubmit={(e) => {
          e.preventDefault();
          void submit();
        }}
      >
        <RadioGroup legend={t("admin.users.reset.how")} name="reset-mode">
          <Radio
            name="reset-mode"
            label={t("admin.users.reset.modeTemporary")}
            checked={mode === "temporary"}
            onChange={() => setMode("temporary")}
          />
          <Radio
            name="reset-mode"
            label={t("admin.users.reset.modeSet")}
            checked={mode === "set"}
            onChange={() => setMode("set")}
          />
        </RadioGroup>
        {mode === "set" && (
          <>
            <Input
              type="password"
              label={t("admin.users.field.newPassword")}
              description={t("admin.users.reset.minLength")}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              autoComplete="new-password"
              required
              minLength={8}
            />
            <Checkbox
              label={t("admin.users.reset.mustChange")}
              checked={mustChange}
              onChange={(e) => setMustChange(e.target.checked)}
            />
          </>
        )}
        <p className="mkt-muted">{t("admin.users.reset.signsOut")}</p>
      </form>
    </Modal>
  );
}
