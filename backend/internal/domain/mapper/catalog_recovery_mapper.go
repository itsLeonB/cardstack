package mapper

import (
	"slices"

	"github.com/itsLeonB/cardstack/backend/internal/domain/dto"
	"github.com/itsLeonB/cardstack/backend/internal/domain/entity"
)

// RecordCatalogRechecks keeps only fetches that can answer a previous failure.
func RecordCatalogRechecks(sources []entity.CatalogSourceReport, history []entity.CatalogAttempt) {
	for i := range sources {
		source := &sources[i]
		for _, prior := range history {
			for _, step := range prior.Steps {
				for _, failure := range step.Failures {
					if failure.Source != source.Source || failure.Operation != "fetch-source-detail" {
						continue
					}
					for _, id := range failure.Identifiers {
						if source.FetchedDetails[id] {
							source.RecheckedDetails = append(source.RecheckedDetails, id)
							delete(source.FetchedDetails, id)
						}
					}
				}
			}
		}
	}
}

type catalogProblem struct{ step, source, operation, reason, id string }

func (p catalogProblem) confirmed(checks map[catalogProblem]bool) bool {
	p.reason = ""
	return checks[p]
}

func catalogRechecks(attempt entity.CatalogAttempt) map[catalogProblem]bool {
	checks := map[catalogProblem]bool{}
	if !attempt.Complete {
		return checks
	}
	for _, step := range attempt.Steps {
		if step.Name != entity.CatalogIngest || step.Outcomes == nil || (step.Status != "completed" && step.Status != "completed-with-warnings" && step.Status != "partially-failed") {
			continue
		}
		for _, source := range step.Outcomes.Sources {
			for _, id := range source.RecheckedDetails {
				checks[catalogProblem{step.Name, source.Source, "fetch-source-detail", "", id}] = true
			}
			if source.ExpansionSets != nil {
				checks[catalogProblem{step.Name, source.Source, "list-expansion-sets", "", ""}] = true
			}
			// Source-record listing totals do not identify which Expansion Sets were checked.
		}
	}
	return checks
}

func catalogProblems(attempt entity.CatalogAttempt) ([]catalogProblem, map[catalogProblem]dto.CatalogRecoveryFailure) {
	var order []catalogProblem
	groups := map[catalogProblem]dto.CatalogRecoveryFailure{}
	for _, step := range attempt.Steps {
		for _, failure := range step.Failures {
			if failure.Severity == "warning" {
				continue
			}
			ids := failure.Identifiers
			if len(ids) == 0 || failure.AffectedCount == nil {
				ids = append(slices.Clone(ids), "")
			}
			for _, id := range ids {
				key := catalogProblem{step.Name, failure.Source, failure.Operation, failure.Reason, id}
				order = append(order, key)
				groups[key] = dto.CatalogRecoveryFailure{Step: step.Name, CatalogFailureReport: failure}
			}
		}
	}
	return order, groups
}

func addCatalogProblem(groups *[]dto.CatalogRecoveryFailure, problem catalogProblem, entry dto.CatalogRecoveryFailure) {
	for i := range *groups {
		group := &(*groups)[i]
		if group.Step == problem.step && group.Source == problem.source && group.Operation == problem.operation && group.Reason == problem.reason && group.RecordedAt.Equal(entry.RecordedAt) {
			if problem.id == "" {
				group.AffectedCount = nil
			} else {
				group.Identifiers = append(group.Identifiers, problem.id)
				if group.AffectedCount != nil {
					group.AffectedCount = new(len(group.Identifiers))
				}
			}
			return
		}
	}
	entry.Identifiers = nil
	if problem.id != "" {
		entry.Identifiers = []string{problem.id}
		entry.AffectedCount = new(1)
	}
	*groups = append(*groups, entry)
}

// ToCatalogRecovery reads newest-first history in reverse so skipped work leaves earlier results intact.
func ToCatalogRecovery(selected entity.CatalogAttempt, history []entity.CatalogAttempt) *dto.CatalogRecovery {
	result := &dto.CatalogRecovery{Recovered: []dto.CatalogRecoveryFailure{}, Recurring: []dto.CatalogRecoveryFailure{}, New: []dto.CatalogRecoveryFailure{}, Unresolved: []dto.CatalogRecoveryFailure{}}
	var order []catalogProblem
	open := map[catalogProblem]dto.CatalogRecoveryFailure{}
	seen := map[catalogProblem]bool{}
	for _, prior := range slices.Backward(history) {
		if prior.Number >= selected.Number {
			continue
		}
		result.ComparedTo = prior.Number
		checks := catalogRechecks(prior)
		for key := range open {
			if key.confirmed(checks) {
				delete(open, key)
			}
		}
		keys, failures := catalogProblems(prior)
		for _, key := range keys {
			if !seen[key] {
				order = append(order, key)
				seen[key] = true
			}
			open[key] = failures[key]
		}
	}
	if result.ComparedTo == 0 {
		return nil
	}
	keys, current := catalogProblems(selected)
	for _, key := range keys {
		target := &result.New
		if seen[key] {
			target = &result.Recurring
		}
		addCatalogProblem(target, key, current[key])
		delete(open, key)
	}
	checks := catalogRechecks(selected)
	for _, key := range order {
		if entry, ok := open[key]; ok {
			target := &result.Unresolved
			if key.confirmed(checks) {
				target = &result.Recovered
			}
			addCatalogProblem(target, key, entry)
		}
	}
	return result
}
