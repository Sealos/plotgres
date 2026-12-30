import { exactTime, timeAgo } from "./time";

export function TimeAgo({ time }: { time: string }) {
  return (
    <time dateTime={time} title={exactTime(time)}>
      {timeAgo(time)}
    </time>
  );
}
