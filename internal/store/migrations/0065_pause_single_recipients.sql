-- Until when one recipient of a channel takes no message, because it said so: the recipients of
-- some channels have nothing to do with each other. It holds for all instances, and also for
-- messages that are added meanwhile, as delivery_pauses does for a whole channel.
CREATE TABLE plotgres.recipient_pauses (
    channel   text        NOT NULL,
    recipient text        NOT NULL CHECK (recipient <> ''),
    until     timestamptz NOT NULL,
    PRIMARY KEY (channel, recipient)
);
