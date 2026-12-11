package com.netcracker.cloud.dbaas.dto;

import com.netcracker.cloud.dbaas.dto.v3.UserRolesServices;
import lombok.Data;
import org.eclipse.microprofile.openapi.annotations.media.Schema;

import java.util.Map;

@Data
public class ClassifierWithRolesRequest implements UserRolesServices {
    @Schema(description = "Classifier is the key that identifies the logical database.", required = true)
    private Map<String, Object> classifier;

    @Schema(description = "Origin service which send request")
    private String originService;

    @Schema(description = "Indicates connection properties with which user role should be returned to a client")
    private String userRole;
}
