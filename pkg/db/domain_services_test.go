package db

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestDomainServicesDoNotRetainDatabaseAggregate(t *testing.T) {
	databaseType := reflect.TypeOf((*Database)(nil))
	services := []interface{}{
		Events{},
		Quality{},
		Imports{},
		Maintenance{},
		Runtime{},
	}

	for _, service := range services {
		serviceType := reflect.TypeOf(service)
		t.Run(serviceType.Name(), func(t *testing.T) {
			for i := 0; i < serviceType.NumField(); i++ {
				field := serviceType.Field(i)
				assert.NotEqual(t, databaseType, field.Type, "%s must declare only focused dependencies", field.Name)
			}
		})
	}
}
