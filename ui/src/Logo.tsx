// gh-site's mark: an S of two chevrons, the same when turned half a turn.
// ui/public/favicon.svg draws the same path.
export function LogoMark({ size = 24 }: { size?: number }) {
  return (
    <svg className="octicon" width={size} height={size} viewBox="0 0 32 32" fill="currentColor" aria-hidden="true" focusable="false">
      <path d="M16.6 .38 4.93 11.07 16.6 24.09V18.4l-6.33-7.07L16.6 5.53ZM15.4 31.62 27.07 20.93 15.4 7.91V13.6l6.33 7.07L15.4 26.47Z" />
    </svg>
  );
}
