package com.netcracker.cloud.dbaas.dao.jpa;

import com.netcracker.cloud.dbaas.DatabaseType;
import com.netcracker.cloud.dbaas.entity.pg.DatabaseRegistry;
import com.netcracker.cloud.dbaas.repositories.pg.jpa.DatabaseRegistryRepository;
import com.netcracker.cloud.dbaas.utils.DatabaseBuilder;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.api.extension.ExtendWith;
import org.mockito.InjectMocks;
import org.mockito.Mock;
import org.mockito.junit.jupiter.MockitoExtension;

import java.util.List;
import java.util.Map;

import static com.netcracker.cloud.dbaas.utils.DatabaseBuilder.TEST_NS;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.mockito.Mockito.when;

@ExtendWith(MockitoExtension.class)
class DatabaseRegistryDbaasRepositoryImplTest {

    private static final String RESOURCE_PREFIX = "resourcePrefix";

    @Mock
    private DatabaseRegistryRepository databaseRegistryRepository;
    @InjectMocks
    private DatabaseRegistryDbaasRepositoryImpl repository;

    @Test
    void findAnyLogDbTypeByNameAndOptionalParams_blankOpenSearchName_findsDatabaseByResourcePrefix() {
        DatabaseRegistry registry = blankNamedOpenSearchRegistry(new DatabaseBuilder());
        when(databaseRegistryRepository.findByNamespace(TEST_NS)).thenReturn(List.of(registry));

        List<DatabaseRegistry> found = repository.findAnyLogDbTypeByNameAndOptionalParams(RESOURCE_PREFIX, TEST_NS);

        assertEquals(List.of(registry), found);
    }

    @Test
    void findAnyLogDbTypeByNameAndOptionalParams_namedPostgresDatabase_findsDatabaseByName() {
        DatabaseRegistry wanted = namedPostgresRegistry("pg-db");
        DatabaseRegistry other = namedPostgresRegistry("other-pg-db");
        when(databaseRegistryRepository.findByNamespace(TEST_NS)).thenReturn(List.of(wanted, other));

        List<DatabaseRegistry> found = repository.findAnyLogDbTypeByNameAndOptionalParams("pg-db", TEST_NS);

        assertEquals(List.of(wanted), found);
    }

    private static DatabaseRegistry namedPostgresRegistry(String name) {
        return new DatabaseBuilder()
                .type(DatabaseType.POSTGRESQL.toString())
                .name(name)
                .registry()
                .build()
                .getDatabaseRegistry().getFirst();
    }

    private static DatabaseRegistry blankNamedOpenSearchRegistry(DatabaseBuilder builder) {
        return builder
                .type(DatabaseType.OPENSEARCH.toString())
                .name("")
                .connectionProperties(List.of(Map.of("resourcePrefix", RESOURCE_PREFIX)))
                .registry()
                .build()
                .getDatabaseRegistry().getFirst();
    }
}
