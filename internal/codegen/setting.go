package codegen

import (
	"slices"
	"strings"
	"unicode"
)

// A setting with one of these names would be given by the system, by the
// properties of the JVM or by the simulation.conf of the template rather than by
// the run alone.
var (
	systemVariables = []string{
		"DISPLAY", "EDITOR", "HOME", "HOSTNAME", "JAVA_HOME", "LANG", "LOGNAME", "MAIL", "OLDPWD", "OS", "PATH",
		"PWD", "SHELL", "SHLVL", "TEMP", "TERM", "TMP", "TMPDIR", "USER", "USERNAME",
	}
	propertyRoots = []string{
		"awt", "file", "ftp", "gatling", "http", "https", "java", "javax", "jdk", "line", "native", "os", "path",
		"picatinny", "stderr", "stdout", "sun", "user",
	}
	// configurationKeywords are the words a line of simulation.conf cannot start
	// with as the name of a setting.
	configurationKeywords = []string{"include"}
	templateSettings      = []string{
		"baseAuthUrl", "baseUrl", "intensity", "pacing", "rampDuration", "scenarioName", "stageDuration",
		"stagesNumber", "testDuration", "wsBaseUrl",
	}
)

// SettingName returns the name of the setting of a run that takes the place of a
// variable of the source, or fallback when no name can be made of the variable.
// A name the run would not have to itself gets the word auth before it.
func SettingName(variable string, fallback string) string {
	name := LowerCamel(variable)
	if name == "" || unicode.IsDigit([]rune(name)[0]) || strings.ContainsFunc(name, isBeyondASCII) {
		name = fallback
	}
	if slices.Contains(systemVariables, EnvName(name)) || slices.Contains(propertyRoots, name) || slices.Contains(templateSettings, name) || slices.Contains(configurationKeywords, name) {
		return "auth" + UpperFirst(name)
	}

	return name
}

// EnvName returns the environment variable that gives a setting its value.
func EnvName(setting string) string {
	return strings.ToUpper(strings.Join(SplitWords(setting), "_"))
}

func isBeyondASCII(r rune) bool {
	return r > unicode.MaxASCII
}
