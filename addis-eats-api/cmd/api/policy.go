package main

import (
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/auth"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/order"
	"https/github.com/Seud-Behru/addis-eats-bacend/internal/user"
)

// canView reports whether the authenticated caller may see the order.
func canView(claims *auth.Claims, o order.Order) bool {
	if claims == nil {
		return false
	}
	switch claims.Role {
	case user.RoleCustomer:
		return o.UserID == claims.Subject
	case user.RoleCourier:
		return o.CourierID == claims.Subject
	case user.RoleRestaurant:
		return o.HasRestaurant(claims.Subject)
	default:
		return false
	}
}

// canCancel reports whether the authenticated caller may cancel the order.
func canCancel(claims *auth.Claims, o order.Order) bool {
	if claims == nil {
		return false
	}
	switch claims.Role {
	case user.RoleCustomer:
		return o.UserID == claims.Subject
	case user.RoleRestaurant:
		return o.HasRestaurant(claims.Subject)
	default:
		return false
	}
}

// canModify reports whether the authenticated caller may transition the order to next.
func canModify(claims *auth.Claims, o order.Order, next order.Status) bool {
	if !canView(claims, o) {
		return false
	}
	switch claims.Role {
	case user.RoleCustomer:
		return next == order.StatusCancelled
	case user.RoleRestaurant:
		return next == order.StatusAccepted || next == order.StatusCooking || next == order.StatusCancelled
	case user.RoleCourier:
		return next == order.StatusOnTheWay || next == order.StatusDelivered
	default:
		return false
	}
}
