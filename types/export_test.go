package types

// RunCommandFlagScopes names the plan scope of every spelling of every flag in the run command's flag set
func RunCommandFlagScopes() map[string]string {
	scopeNames := map[configScope]string{
		scopeUnclassified: "unclassified",
		scopeEntry:        "entry",
		scopeRun:          "run",
		scopeRefused:      "refused",
		scopeTypedOnly:    "typed-only",
	}
	suiteConfig, reporterConfig, cliConfig, goFlagsConfig := NewDefaultSuiteConfig(), NewDefaultReporterConfig(), NewDefaultCLIConfig(), NewDefaultGoFlagsConfig()
	flagSet, err := BuildRunCommandFlagSet(&suiteConfig, &reporterConfig, &cliConfig, &goFlagsConfig)
	if err != nil {
		panic(err)
	}
	scopes := map[string]string{}
	for _, flag := range flagSet.flags {
		for _, name := range []string{flag.Name, flag.DeprecatedName} {
			if name != "" {
				scopes[name] = scopeNames[flag.configScope]
			}
		}
	}
	return scopes
}
