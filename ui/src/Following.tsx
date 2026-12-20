import { BellIcon, BellSlashIcon } from "@primer/octicons-react";
import { Avatar } from "./Avatar";
import type { Following } from "./gen/server";
import { ItemLink, StateIcon } from "./ItemRow";
import { useInbox } from "./unread";
import { Out, userURL } from "./GitHub";

// reasons say why GitHub sends the viewer an item's notifications, from
// the reason of its thread in the inbox.
const reasons: Record<string, string> = {
  assign: "you were assigned",
  author: "you opened it",
  comment: "you commented on it",
  mention: "you were mentioned",
  team_mention: "your team was mentioned",
  review_requested: "your review was requested",
  state_change: "you changed its state",
  subscribed: "you watch the repository",
  manual: "you subscribed to it",
  ci_activity: "of its checks",
};

// FollowSections are the last of an issue's or a pull request's side: what
// it links to, its notifications for the viewer, and who took part.
export function FollowSections(props: {
  // f is missing from a server older than the page
  f?: Following;
  repo: string;
  number: number;
  pr: boolean;
  busy?: boolean;
  onSubscribe: (on: boolean) => void;
}) {
  const { f, repo, number, pr } = props;
  const inbox = useInbox();
  const thread = inbox.data?.notifications.find((n) => n.repo.toLowerCase() === repo.toLowerCase() && n.number === number);
  if (!f) return null;
  const subscribed = f.subscription === "SUBSCRIBED";
  const why = thread && reasons[thread.reason];
  return (
    <>
      <section className="side-box">
        <h3 className="side-box-title">Development</h3>
        {f.linked.length === 0 ? (
          <p className="color-fg-muted f6 m-0">{pr ? "No issue is closed by it." : "No pull request closes it."}</p>
        ) : (
          f.linked.map((r) => (
            <ItemLink key={`${r.repo}#${r.number}`} item={r} className="side-link">
              <StateIcon item={r} /> <span>{r.title}</span>
            </ItemLink>
          ))
        )}
      </section>
      <section className="side-box">
        <h3 className="side-box-title">Notifications</h3>
        {f.canSubscribe && !f.noScope && (
          <button type="button" className="btn btn-sm btn-block" disabled={props.busy} onClick={() => props.onSubscribe(!subscribed)}>
            {subscribed ? <BellSlashIcon size={14} /> : <BellIcon size={14} />} {subscribed ? "Unsubscribe" : "Subscribe"}
          </button>
        )}
        <p className="color-fg-muted f6 mt-2 mb-0">
          {subscribed
            ? why
              ? `You're receiving notifications because ${why}.`
              : "You're receiving notifications of it."
            : f.subscription === "IGNORED"
              ? "You're ignoring the repository, so nothing of it is sent to you."
              : "You're not receiving notifications of it."}
        </p>
        {f.canSubscribe && f.noScope && (
          <p className="color-fg-muted f6 mt-2 mb-0">
            To change it, run <code>gh auth refresh -s notifications</code>.
          </p>
        )}
      </section>
      {f.participantCount > 0 && (
        <section className="side-box">
          <h3 className="side-box-title">
            {f.participantCount} {f.participantCount === 1 ? "participant" : "participants"}
          </h3>
          <div className="side-people">
            {f.participants.map((p) => (
              <Out key={p} href={userURL(p)} title={p}>
                <Avatar login={p} size={24} />
              </Out>
            ))}
          </div>
        </section>
      )}
    </>
  );
}
