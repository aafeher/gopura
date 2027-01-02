# Data model

PostgreSQL, one schema, `snake_case`, singular table names. This is the agreed starting point. Once migrations exist, they are the source of truth for columns, and this page keeps the meaning and the rules.

## Conventions

- Primary keys are UUIDv7, except for `session`, whose key is the hash of the ID in the cookie. Times are `timestamptz` in UTC. Dates chosen by people are stored with the meaning "until the end of this day" in the time zone of the organization, which is a [setting](operations.md#settings-of-the-installation).
- Fixed values are `text` with a `check` constraint, not database enums.
- Every table has `created_at`. Tables that can be edited have `updated_at` and `version` for optimistic locking.
- Texts entered by administrators in several languages are `jsonb`, keyed by language tag. The default language is required.
- Foreign keys always exist. Rules that the database can enforce are enforced there too.

## Tables

### Directory

| Table            | Main columns                                                                                                                                                                                                                                                                                        |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `person`         | `keycloak_user_id`, `username`, `email`, `display_name`, `given_name`, `family_name`, `manager_id`, `status` (`invited`, `active`, `left`), `former_status`, `invited_at`, `ends_on`, `locale`, `theme`                                                                                             |
| `application`    | `key`, `name`, `description`, `url`, `owner_id`, `connection` (`oidc`, `saml`, `manual`), `entity_id`, `redirect_uris`, `logout_url`, `pkce`, `signature_algorithm` (`ES256`, `RS256`), `review_months`, `next_review_on`, `keycloak_client_id`, `keycloak_version`, `status` (`active`, `retired`) |
| `role`           | `application_id`, `key`, `name`, `description`, `keycloak_group_id`, `max_days`, `requestable`, `critical`                                                                                                                                                                                          |
| `approval_step`  | `role_id`, `position`, `approver_kind` (`manager`, `application_owner`, `person`), `approver_id`                                                                                                                                                                                                    |
| `deputy`         | `person_id`, `deputy_id`, `valid_from`, `valid_until`, `ended_at`                                                                                                                                                                                                                                   |
| `role_exclusion` | `role_a_id`, `role_b_id`, `reason`, `ended_at`                                                                                                                                                                                                                                                      |
| `portal_role`    | `person_id`, `role` (`administrator`, `auditor`), `ended_at`                                                                                                                                                                                                                                        |

Empty fields have a meaning:

- `entity_id`: the application does not use SAML.
- `logout_url`: the application does not hear when a session ends. Only OIDC can have it.
- `keycloak_client_id`, `keycloak_group_id`: the application is `manual`, or it is not set up yet.
- `keycloak_version`: the same. Otherwise it is the `updated_at` that the sign-in engine has. As long as the two differ, a change is on its way, and the application is not ready. After a failed attempt it is empty.
- `owner_id`: the application has no owner.
- `max_days`: no limit. `ends_on`: no planned leaving date.
- `given_name`, `family_name`: the sign-in engine did not know them at the last sign-in.
- `manager_id`: the person has no manager.
- `locale`, `theme`: the person has not chosen. `browser` and `system` are choices too, so that another device follows them.
- `invited_at`: no invitation is on its way, because none was needed or sending failed.
- `approver_id`: filled only if `approver_kind` is `person`.

A person is added by an invitation, or at the first sign-in if the account was made in the sign-in engine. Whoever is invited becomes `active` with the first sign-in. The [first administrator](operations.md#the-first-administrator) is added at the start of the portal, together with the role. A portal role is never deleted, it ends. The portal is the source of the names and the address. For an account that was made in the sign-in engine the first sign-in fills them in, and as long as the portal knows no given name, every later one does. A change in the portal is passed on to the engine. The `username` never changes in the portal, and a sign-in copies it. Only `keycloak_user_id` says who somebody is, because a name can go to another person later. An [invitation that is sent again](security.md#sign-in-and-sessions) changes it, and the table refuses that as soon as somebody has signed in.

Whoever is deactivated has the status `left`, and `former_status` keeps what they were. Their sessions, every access, their open requests, their invitation, their portal roles, their deputy and the places that they take for others end in the same transaction. If they come back, they are `active` or `invited` as before. Everything else stays ended, and an invitation has to be sent again. Nothing else about somebody who has left can be changed.

`ends_on` is the last day of somebody who is going to leave, in the time zone of the organization. Until it is over they can do everything, and the interface shows them as leaving. Then the portal deactivates them, and the log names no actor. Nobody sets their own last day, and whoever has one cannot be chosen as a manager, as the owner of an application or to decide about a role.

A change of `locale` or `theme` is not logged and is no new version of the person.

The `key` of an application is its client ID. With SAML that is the `entity_id`, which can change. No two applications introduce themselves with the same name, whether it is a key or an entity ID. The `key` of a role is what the application finds in the token. Neither `key` ever changes, and the portal has no right to change them. Two keys of roles in one application differ by more than upper and lower case. The names that the sign-in engine and the portal need for themselves are refused. `redirect_uris`, `pkce` and `signature_algorithm` count for OIDC only. Everything else can change, and a change of a role is a new version of its application. Applications and roles are never deleted. A `retired` application keeps its roles and the groups with their members, and can come back.

Every role has at least one `approval_step`, so that nobody gets it without a decision. A new role begins with the manager. If `requestable` is off, nobody can ask for the role any more, but whoever has it keeps it. There can be up to five, which follow each other in the order of `position`. If they change, the earlier rows go and the log keeps what they said. For a role that is `critical`, every step needs a [fresh sign-in](security.md#sign-in-and-sessions) of whoever approves it.

A `deputy` decides in the place of the person from `valid_from` until the end of `valid_until`, at most a year ahead. The person chooses them, and can still decide too. There is one at a time, so a new choice ends the earlier one. A deputy takes the place of the person only, not of those whose deputy that person is, and whoever has left takes no place at all. A request that waits for the administrators has nobody whose place a deputy could take. Somebody who has to decide in one step and is the deputy for another can decide in both. The log names both people.

### Process

| Table            | Main columns                                                                                                                                                                            |
| ---------------- | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `access_request` | `requester_id`, `subject_id`, `role_id`, `reason`, `valid_until`, `status` (`pending`, `approved`, `rejected`, `cancelled`), `closed_at`                                                |
| `request_step`   | `request_id`, `position`, `approver_kind`, `approver_id`, `reminded_at`, `passed_on_at`                                                                                                 |
| `decision`       | `request_id`, `position`, `approver_id`, `result` (`approve`, `reject`), `comment`, `decided_at`                                                                                        |
| `assignment`     | `person_id`, `role_id`, `request_id`, `valid_from`, `valid_until`, `ended_at`, `end_reason` (`expired`, `extended`, `revoked`, `review`, `left`)                                        |
| `work_item`      | `assignment_id`, `kind` (`keycloak_add`, `keycloak_remove`, `manual_add`, `manual_remove`), `status` (`open`, `done`, `replaced`), `created_at`, `done_at`, `done_by_id`, `reminded_at` |

`valid_until` is the last day, in the time zone of the organization: the access ends when that day ends. It is always there. If a role has no `max_days`, the last day is at most ten years away. People ask only for themselves, and only one request for the same person and role waits at a time. A request gets a copy of the steps of its role in `request_step`, so a later change of the role counts for new requests only, and nobody can take a step out of an open one. It waits for the first step without a `decision`. Who has to decide there is not written down but worked out anew each time, so a change of the manager or the owner counts for open requests too. Somebody who has to decide in two steps decides twice. A request is refused if nobody but the person themselves could decide about one of its steps. A closed request never changes again. Whoever is deactivated has their open requests cancelled.

Nobody waits for ever. If a step has no decision for 3 days, whoever has to decide gets a reminder by e-mail, and `reminded_at` says so. After 7 days the step is passed on: the owner of the application may decide too, this person and the administrators get a message, and `passed_on_at` says so. Both happen once in each step, which has its own time. If there is nobody else to ask, or the administrators have to decide anyway, nothing is passed on. Whoever had to decide can still do so. Passing on is in the log, because it changes who may decide. The times are days of the calendar and cannot be set.

Only whoever has to decide, or their deputy or an administrator in their place, sees a request of somebody else, and the owner of the application once it is passed on. If one of these decides in the place of another person, the entry in the log names that person as `in_place_of`. A rejection needs a `comment`, and ends the request in any step. The comments are read by whoever has asked and by those who decide in the later steps. Only the approval of the last step gives the role. An approval is refused if the last day has passed or the application is retired by then. Whoever has a role can only ask for a later last day. The approval ends the earlier assignment and begins a new one in the same transaction, so nobody loses the role in between. Decisions and assignments are never changed, an assignment only ends. A request that still waits when its last day is over is cancelled.

Two roles of a `role_exclusion` exclude each other: whoever has one of them cannot get the other, and cannot get more time either. An administrator sets this, for roles of one or of two applications. It is checked when somebody asks, and again at the approval of the last step, because the person may have got the other role meanwhile. An open request does not count, since nobody knows its result. Neither does a role that has ended but still has to be taken away by hand, so that somebody can have both for a while. An approval of an earlier step is allowed, and whoever decides there sees the conflict. Two approvals for the same person wait for each other, so that they cannot give both roles. Nobody loses a role because of a new exclusion: the page of the application names whoever has both. The `reason` is read by whoever cannot get a role because of it, and by those who decide.

A `work_item` says whether the sign-in engine knows the beginning or the end of an assignment already. The job that passes it on names the person and the role, and reads the rest when it runs. The number of attempts and the last error are in the job.

If the application is `manual`, the sign-in engine never hears of it, and the `work_item` is a task for a person: to give the role in the application (`manual_add`), or to take it away (`manual_remove`). The owner of the application and their deputy get a message, or the administrators if there is nobody. Whoever has left is nobody, and then their deputy does not count either. Any administrator can do it too. A new owner gets the message too if something waits. After 3 days there is one reminder, which goes to the administrators as well. Whoever has done it says so, and the log keeps that. Until then the person sees that the access is still being set up. More time for the same role is no task. A new task about the same person and role replaces an open one (`replaced`): whoever loses a role before somebody gave it still has to be looked at, because nobody knows whether it was given without a word. Somebody may say that their own access has been given, because others have approved it. That it has been taken away is for somebody else to confirm, so the person neither sees that task nor can close it. If nobody else among the owner and the deputy can, the administrators get the message at once. If there is nobody else at all, the task stays open. The `connection` is chosen when the application is added and never changes. The daily check cannot see into such an application, so nobody notices what is changed there by hand.

The `reason` and the `comment` are what people wrote, so they are in these tables only and never in the log.

### Control

| Table              | Main columns                                                                                                                                                                                        |
| ------------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `drift_check`      | `started_at`, `finished_at`, `accounts`                                                                                                                                                             |
| `drift`            | `person_id`, `role_id`, `account_id`, `account_name`, `application_id`, `role_key`, `kind` (`extra`, `missing`), `detected_at`, `resolved_at`, `resolved_by_id`, `resolution` (`corrected`, `gone`) |
| `review`           | `application_id`, `starts_on`, `due_on`, `reminded_at`, `warned_at`, `closed_at`                                                                                                                    |
| `review_item`      | `review_id`, `assignment_id`, `reviewer_id`, `result` (`keep`, `remove`), `decided_at`                                                                                                              |
| `audit_event`      | `sequence`, `at`, `actor_id`, `action`, `object_type`, `object_id`, `before`, `after`                                                                                                               |
| `audit_link`       | `position`, `sequence`, `previous_hash`, `hash`                                                                                                                                                     |
| `audit_checkpoint` | `position`, `hash`, `signature`, `key_id`, `at`                                                                                                                                                     |

**Drift.** Right after its start and once a day the portal reads what every account really has in the sign-in engine, whatever gave it: the group of a role, another group or one above it, another role that contains it, or the role itself. A check that was interrupted begins again after half an hour. The accounts of services count too. It compares that with the active assignments. Roles of retired applications do not count, and neither does what has changed since the check began or is still being passed on. A difference that is new gets a row, an entry in the log and an e-mail to every administrator. Nothing is repaired without a person, see [D-15](decisions.md#d-15-drift-is-reported-not-repaired). An administrator has it corrected, and a job then gives or takes the role (`corrected`). Only a role that another role contains has to be removed in the sign-in engine: the log of the portal says so. If a later check does not find it any more, it is `gone`. `person_id` and `role_id` are empty if only the engine knows the account or the role. The log then has the key of the role, and never the name of the account.

**Reviews.** A `review` asks whether everybody who has access to an application still needs it. It begins every `review_months` (3, 6 or 12), or when an administrator wants one, and there is one open review of an application at a time. Every assignment that is active then gets a `review_item`. Whoever gets a role later comes into the next review. A retired application gets no new review, unless it is `manual`: there everybody keeps their access until it ends.

**Access report.** It says how access was during one day, in the time zone of the organization: every `assignment` that was active at some moment of it, and every one that had ended but was still to be taken away. What came after that day is left out. An access that was not in the application yet is named as such. It reads the same tables that decide about access: assignments, decisions, reviews and differences are never deleted. Only whether an application was retired on that day comes from the log. Only the names are the ones of today, and roles of the portal are part of it. An extension counts as the same access with a new approval: it began when the first part did, and a review before the extension is not repeated.

The owner of the application decides for each item, because a role has no owner of its own. Who may decide in their place is the same as for a request: the deputy and the administrators. Nobody decides about their own access, so that of the owner is for the administrators. If there is nobody else who could decide, as for the only administrator, the access stays as it is, and the item has no `result`. To remove an access ends its assignment in the same transaction. A decision is never changed. An access that ends in another way meanwhile needs none.

A review lasts 21 days. After 7 days whoever still has something to decide gets a reminder. Three days before the end everybody who may decide is warned, the administrators too. What nobody has confirmed when the last day is over ends, and its item has `remove` without a `reviewer_id`. Nothing ends without that warning: if the portal was off and it goes out late, `due_on` moves, so that three days are left. The warning counts when its e-mails are in the queue. Whether a mail server takes them is on the page about the status. With the last decision, or after the last day, the review is closed. The times are days of the calendar and cannot be set.

**The chain over the log.** Each entry has a link. Its `hash` is SHA-256 over the hash of the link before it and the entry as `audit_content` writes it. The first one begins with 32 zero bytes. The database adds the link at the very end of the transaction, so the links are in the order in which the transactions ended, and the `position` has no gaps. The running portal cannot write links. Once an hour it signs the newest one: that is a row in `audit_checkpoint`.

### Technical

| Table     | Main columns                                                                                                                   |
| --------- | ------------------------------------------------------------------------------------------------------------------------------ |
| `session` | `token_hash`, `person_id`, `keycloak_session_id`, `tokens_encrypted`, `signed_in_at`, `last_seen_at`, `expires_at`, `ended_at` |
| `setting` | `key`, `value`, `value_encrypted`, `updated_by_id`                                                                             |

`signed_in_at` is when the person proved who they are, which can be before the session began. An ended session has `ended_at` and no tokens. The only token is the one with which the portal renews the session in the sign-in engine.

The job queue and the migration tool add their own tables. The names of the ones of the queue begin with `river_`. A job names only IDs, such as those of a person and a role, and reads the rest when it runs.

## Rules the code must keep

1. **Nobody decides about their own access.** Neither the requester nor the person who would get the role may approve, not even as a deputy.
2. **No step is skipped.** If a step has no valid approver, it goes to the application owner, then to the administrators.
3. **Exclusions are checked twice:** when requesting and at the final approval.
4. **Approval is one transaction.** Assignment, work item, log entry and job are written together or not at all. Keycloak is called only afterwards, by the job.
5. **Calls to Keycloak can be repeated.** "Already a member" is success.
6. **Nothing is deleted.** Things end: they get an end time and a reason. Only the steps of a role, a setting, are replaced.
7. **The log only grows.** The database role of the running application may read and insert in `audit_event`, nothing else. The database adds the link to the chain itself.
8. **The log holds no secrets and no personal data.** It refers to people by ID. A person who left can be anonymized after the retention period without breaking the chain.
9. **Nobody is above themselves.** The manager of a person never reports to that person, directly or through others.
10. **There always is an administrator** once there has been one, because nobody can end their own role or deactivate themselves. There also always is one without a leaving date: a change after which there would be none is refused.
11. **One active assignment** per person and role, guaranteed by a unique index.
12. **Every change of access has a log entry**, written in the same transaction.

## Retention

| Data                                  | Default                                                          |
| ------------------------------------- | ---------------------------------------------------------------- |
| Log, requests, decisions, assignments | Kept forever. Administrators may set a limit.                    |
| People who left                       | Kept. Anonymization can be switched on with a waiting period.    |
| Ended portal sessions                 | 30 days, without tokens                                          |
| Jobs                                  | 24 hours after they are done, with the errors of failed attempts |
