import { PageHeader, reportBody } from "../ui";
import { McpServer } from "./settings/McpServer";
import { ReauthProvider } from "./settings/Reauth";

export function McpChecker() {
  return (
    <>
      <PageHeader title="MCP checker" />
      <div className={reportBody}>
        <div className="report-width">
          <ReauthProvider>
            <McpServer />
          </ReauthProvider>
        </div>
      </div>
    </>
  );
}
