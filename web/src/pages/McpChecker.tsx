import { useEntity } from "../routing";
import { PageHeader, reportBody } from "../ui";
import { McpServer } from "./settings/McpServer";
import { ReauthProvider } from "./settings/Reauth";

export function McpChecker() {
  const { current } = useEntity();
  return (
    <>
      <PageHeader title="MCP checker" context={current?.name} />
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
