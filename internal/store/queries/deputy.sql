-- name: DeputyOf :one
-- The one that is not over yet.
select d.deputy_id, p.display_name, p.username, p.status, d.valid_from, d.valid_until
from deputy d join person p on p.id = d.deputy_id
where d.person_id = @person_id and d.ended_at is null and d.valid_until >= @today::date;

-- name: DeputiesOn :many
-- Who takes the place of whom on a day. Whoever has left takes no place.
select d.person_id, d.deputy_id
from deputy d join person p on p.id = d.deputy_id
where d.ended_at is null and @today::date between d.valid_from and d.valid_until and p.status = 'active';

-- name: EndDeputies :many
-- The deputy of a person, and with a deputy also everybody whose place that one takes.
update deputy set ended_at = greatest(@now::timestamptz, created_at), updated_at = greatest(@now::timestamptz, updated_at + interval '1 microsecond')
where ended_at is null and (person_id = @person_id or deputy_id = sqlc.narg(deputy_id)::uuid)
returning person_id, deputy_id, valid_from, valid_until;

-- name: AddDeputy :exec
insert into deputy (person_id, deputy_id, valid_from, valid_until, created_at, updated_at)
values (@person_id, @deputy_id, @valid_from, @valid_until, @now, @now);

-- name: Colleagues :many
-- Every word has to be somewhere in the names. The address is nobody's business here.
select id, display_name, username from person
where status = 'active' and id <> @person_id
  and not exists (
    select from unnest(@words::text[]) word
    where position(search_text(word) in search_text(display_name || ' ' || username)) = 0
  )
order by display_name collate "und-x-icu", id
limit @most;
