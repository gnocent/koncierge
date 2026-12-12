package assistant

// openScreenParams is the properties of open_screen: the trunk (the parameters shared by several domains, in
// guidance.go) and, merged over it, those of each domain in a fixed order. A name declared twice is refused.
func openScreenParams(trunk map[string]any) map[string]any {
	for _, domain := range []map[string]any{paramsPhysique, paramsDonnees, paramsConsommation, paramsExploitation, paramsOrganisation, paramsHors} {
		for name, p := range domain {
			if _, dup := trunk[name]; dup {
				panic("open_screen: the parameter " + name + " is declared twice")
			}
			trunk[name] = p
		}
	}
	return trunk
}
