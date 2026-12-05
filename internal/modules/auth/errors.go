package auth

import "errors"

var (
	ErrInvalidCredentials        = errors.New("بيانات الاعتماد غير صالحة")
	ErrUserNotFound              = errors.New("المستخدم غير موجود")
	ErrRoleNotFound              = errors.New("الدور غير موجود")
	ErrBranchNotFound            = errors.New("الفرع غير موجود")
	ErrOTPInvalid                = errors.New("رمز التحقق غير صالح أو منتهي الصلاحية")
	ErrUnauthorized              = errors.New("غير مصرح لك بالوصول")
	ErrCrossBranchForbidden      = errors.New("غير مصرح: لا تملك صلاحية الوصول إلى فروع أخرى")
	ErrInsufficientPrivilege     = errors.New("غير مصرح: لا تملك الصلاحية لمنح هذا الدور أو الصلاحيات")
	ErrProtectedSystemRole       = errors.New("غير مصرح: لا يمكن تعديل أو حذف الأدوار الأساسية للنظام")
	ErrProtectedDeveloperAccount = errors.New("حساب المطور محمي ولا يمكن تعديله أو حذفه")
)
