claudedesktop)
 name="Claude"
 type="zip"
 releaseFeed=$(curl -fsL "https://downloads.claude.ai/releases/darwin/universal/RELEASES.json")
 downloadURL=$(getJSONValue "${releaseFeed}" "releases[0].updateTo.url")
 expectedTeamID="Q6L2SF6YDW"
 ;;
