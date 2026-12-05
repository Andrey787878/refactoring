// Package retake содержит общие правила доменного вида пересдачи.
package retake

// Kind — допустимый вид пересдачи.
type Kind string

const (
	Regular    = "regular"
	Commission = "commission"
)

const (
	MinRegularTeachers    = 1
	MinCommissionTeachers = 3
)

// ParseKind проверяет внешнее строковое представление вида пересдачи.
func ParseKind(value string) (Kind, bool) {
	kind := Kind(value)
	switch kind {
	case Regular, Commission:
		return kind, true
	default:
		return "", false
	}
}

// MinimumTeachers возвращает необходимый размер преподавательского состава.
// Для неизвестного Kind возвращает 0; перед вызовом внешние значения следует
// проверять через ParseKind.
func (k Kind) MinimumTeachers() int32 {
	switch k {
	case Regular:
		return MinRegularTeachers
	case Commission:
		return MinCommissionTeachers
	default:
		return 0
	}
}
