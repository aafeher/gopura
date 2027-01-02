import { t, textOf } from "../../i18n";
import type { Held, Report } from "./queries";

export const stateTexts = (): Record<Held["state"], string> => ({
  active: t("report.state.active"),
  waits: t("applications.status.settingUp"),
  left: t("report.state.left"),
});
export const reasonTexts = (): Record<
  NonNullable<Held["endReason"]>,
  string
> => ({
  expired: t("log.value.expired"),
  revoked: t("report.revoked"),
  review: t("log.value.review"),
  left: t("log.value.left"),
});
export const portalRoleTexts = (): Record<
  Report["portalRoles"][number]["role"],
  string
> => ({
  administrator: t("people.administrator"),
  auditor: t("people.auditor"),
});

/** What is active and has an end was so until some time of that day. */
const stateOf = (state: Held["state"], endedOn: string | undefined) =>
  state === "active" && endedOn ? t("report.state.ended") : stateTexts()[state];

const named = ({ displayName, username }: Held["person"]) =>
  `${displayName} (${username})`;

/** The report as a table: one row for each role that somebody had. Days look like 2027-03-05 everywhere. */
export function tableOf(
  { access, applications, portalRoles }: Report,
  application?: string,
): string[][] {
  const names = new Map(
    applications.map((one) => [one.id, textOf(one.name)] as const),
  );
  return [
    [
      t("report.column.application"),
      t("report.column.role"),
      t("report.column.person"),
      t("report.column.username"),
      t("report.column.state"),
      t("report.column.since"),
      t("report.column.lastDay"),
      t("report.column.endedOn"),
      t("report.column.endReason"),
      t("report.column.approvals"),
      t("report.column.confirmedBy"),
      t("report.column.confirmedOn"),
    ],
    ...access
      .filter((one) => !application || one.applicationId === application)
      .map((one) => [
        names.get(one.applicationId) ?? "",
        textOf(one.role.name),
        one.person.displayName,
        one.person.username,
        stateOf(one.state, one.endedOn),
        one.since,
        one.lastDay,
        one.endedOn ?? "",
        one.endReason ? reasonTexts()[one.endReason] : "",
        one.approvals.map(({ by, on }) => `${named(by)} ${on}`).join("; "),
        one.confirmed ? named(one.confirmed.by) : "",
        one.confirmed?.on ?? "",
      ]),
    ...(application
      ? []
      : portalRoles.map(({ role, person, since, endedOn }) => [
          "Gopura",
          portalRoleTexts()[role],
          person.displayName,
          person.username,
          stateOf("active", endedOn),
          since,
          "",
          endedOn ?? "",
          ...Array.from({ length: 4 }, () => ""),
        ])),
  ];
}
