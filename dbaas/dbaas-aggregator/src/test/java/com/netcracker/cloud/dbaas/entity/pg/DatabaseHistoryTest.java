package com.netcracker.cloud.dbaas.entity.pg;

import com.netcracker.cloud.dbaas.DatabaseType;
import com.netcracker.cloud.dbaas.utils.DatabaseBuilder;
import org.junit.jupiter.api.Test;

import java.util.List;
import java.util.Map;

import static org.junit.jupiter.api.Assertions.assertEquals;

class DatabaseHistoryTest {

    @Test
    void newDatabaseHistory_blankOpenSearchName_usesResourcePrefixAsName() {
        String resourcePrefix = "resourcePrefix";
        DatabaseRegistry registry = new DatabaseBuilder()
                .type(DatabaseType.OPENSEARCH.toString())
                .name("")
                .connectionProperties(List.of(Map.of("resourcePrefix", resourcePrefix)))
                .registry()
                .build()
                .getDatabaseRegistry().getFirst();

        DatabaseHistory history = new DatabaseHistory(registry);

        assertEquals(resourcePrefix, history.getName());
    }

    @Test
    void newDatabaseHistory_namedPostgresDatabase_usesDatabaseName() {
        DatabaseRegistry registry = new DatabaseBuilder()
                .type(DatabaseType.POSTGRESQL.toString())
                .name("pg-db")
                .connectionProperties(List.of(Map.of("resourcePrefix", "resourcePrefix")))
                .registry()
                .build()
                .getDatabaseRegistry().getFirst();

        DatabaseHistory history = new DatabaseHistory(registry);

        assertEquals("pg-db", history.getName());
    }
}
