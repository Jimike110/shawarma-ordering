package app

import (
	"math"
	"strings"
	"unicode/utf8"
)

func nutritionJSON(n *Nutrition) any {
	if n == nil {
		return nil
	}
	return mustJSON(n)
}

func (p *Product) validateDetails() error {
	if n := p.Nutrition; n != nil {
		if n.Basis != "100g" && n.Basis != "100ml" && n.Basis != "portion" {
			return problem(400, "Укажите основание КБЖУ: на 100 г, 100 мл или порцию.")
		}
		for _, value := range []*float64{n.Calories, n.Proteins, n.Fats, n.Carbohydrates} {
			if value != nil && (math.IsNaN(*value) || math.IsInf(*value, 0) || *value < 0 || *value > 100000) {
				return problem(400, "Проверьте значения КБЖУ.")
			}
		}
	}
	if len(p.OptionGroups) > 12 {
		return problem(400, "Слишком много групп опций.")
	}
	options := map[string]bool{}
	for _, option := range p.Options {
		options[option.ID] = option.ToppingID == 0
	}
	groups, assigned := map[string]bool{}, map[string]bool{}
	for _, group := range p.OptionGroups {
		if len(group.ID) < 1 || len(group.ID) > 40 || groups[group.ID] || strings.TrimSpace(group.Name) == "" || utf8.RuneCountInString(group.Name) > 80 || group.MinSelected < 0 || group.MaxSelected < group.MinSelected || group.MaxSelected > 12 || group.MaxSelected > len(group.OptionIDs) || len(group.OptionIDs) == 0 {
			return problem(400, "Проверьте название и ограничения группы опций.")
		}
		groups[group.ID] = true
		for _, id := range group.OptionIDs {
			if !options[id] || assigned[id] {
				return problem(400, "Опция должна относиться только к одной существующей группе.")
			}
			assigned[id] = true
		}
	}
	if p.OptionGroups == nil {
		p.OptionGroups = []ProductOptionGroup{}
	}
	return nil
}

func (p Product) validateSelection(selected []string) error {
	chosen := map[string]bool{}
	for _, id := range selected {
		chosen[id] = true
	}
	for _, group := range p.OptionGroups {
		count := 0
		for _, id := range group.OptionIDs {
			if chosen[id] {
				count++
			}
		}
		if count < group.MinSelected || count > group.MaxSelected {
			return problem(409, "Проверьте выбор в группе «"+group.Name+"» для «"+p.Name+"».")
		}
	}
	return nil
}
