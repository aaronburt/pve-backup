package exitcode

type Code int

const (
	OK           Code = 0
	Partial      Code = 1
	Preflight    Code = 2
	RepoError    Code = 3
	OffsiteSync  Code = 4
	OffsiteCheck Code = 5
	Interrupted  Code = 6
	Unexpected   Code = 7
)

func (c Code) Int() int { return int(c) }

func (c Code) String() string {
	switch c {
	case OK:
		return "ok"
	case Partial:
		return "partial"
	case Preflight:
		return "preflight"
	case RepoError:
		return "repo-error"
	case OffsiteSync:
		return "offsite-sync-error"
	case OffsiteCheck:
		return "offsite-check-error"
	case Interrupted:
		return "interrupted"
	case Unexpected:
		return "unexpected-error"
	default:
		return "unknown"
	}
}
