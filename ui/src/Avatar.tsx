import { useState } from "react";

// avatarURL is where GitHub keeps login's picture.
function avatarURL(login: string, size: number): string {
  return `https://github.com/${login}.png?size=${size * 2}`;
}

// Avatar is a person's picture, read through the server's image proxy, as
// the page may load images only from it. When GitHub has none, and for a
// bot whose picture GitHub did not give, it is the login's first letter: a
// bot's picture is found only by its app's ID.
// src is a picture GitHub gave a URL for, such as a team's or a bot's,
// which its name does not find.
export function Avatar({ login, size = 20, src }: { login?: string; size?: number; src?: string }) {
  const [failed, setFailed] = useState(false);
  const name = login || "ghost";
  const style = { width: size, height: size, fontSize: Math.round(size * 0.5) };
  if (failed || ((!login || login.endsWith("[bot]")) && !src))
    return (
      <span className="avatar avatar-letter" style={style} aria-hidden="true">
        {name[0].toUpperCase()}
      </span>
    );
  return (
    <img
      className="avatar"
      style={style}
      src={`/proxy?${new URLSearchParams({ u: src || avatarURL(login!, size) })}`}
      alt=""
      loading="lazy"
      onError={() => setFailed(true)}
    />
  );
}
