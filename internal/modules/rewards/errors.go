package rewards

import "errors"

var (
	ErrNotFound         = errors.New("المكافأة غير موجودة")
	ErrAlreadyPaid      = errors.New("تم صرف هذه المكافأة بالفعل")
	ErrCannotDeletePaid = errors.New("لا يمكن حذف مكافأة تم صرفها بالفعل")
	ErrForbiddenBranch  = errors.New("لا تملك صلاحية على هذا الفرع")
	ErrInvalidStatus    = errors.New("حالة الفلتر غير صالحة")
	ErrTooManyEmployees = errors.New("الحد الأقصى لإصدار المكافآت في الدفعة الواحدة 200 موظف")
	ErrInvalidAmount    = errors.New("قيمة المكافأة يجب أن تكون أكبر من 0 وأقل من 50,000 ر.س")
	ErrNoValidEmployees = errors.New("لم يتم العثور على معرّفات موظفين صالحة")
	ErrEmployeesMissing = errors.New("لم يتم العثور على الموظفين المحددين ضمن نطاق الفرع")
)
